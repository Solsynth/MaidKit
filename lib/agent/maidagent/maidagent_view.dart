import 'dart:async';
import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/shared/presentation/ansi_log_view.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_agents.dart';
import 'maidagent_composer.dart';
import 'maidagent_diff_panel.dart';
import 'maidagent_files_panel.dart';
import 'maidagent_models.dart';
import 'maidagent_new_session_dialog.dart';
import 'maidagent_providers.dart';
import 'maidagent_service.dart';
import 'maidagent_terminal.dart';
import 'maidagent_timeline.dart';

enum _SessionFilter { all, active, attention, exited }

enum _WorkspacePane { session, changes, files }

/// Coding-agents control plane (Paseo-inspired): discovers and orchestrates
/// coding-agent CLIs across this device, SSH hosts and MaidCafe daemons with a
/// status-first sidebar, isolated Git worktree launching, live terminal + event
/// timeline, Git Changes diff viewer, and working-directory file browser.
class MaidAgentView extends ConsumerStatefulWidget {
  const MaidAgentView({super.key});

  @override
  ConsumerState<MaidAgentView> createState() => _MaidAgentViewState();
}

class _MaidAgentViewState extends ConsumerState<MaidAgentView> {
  final _input = TextEditingController();
  final _inputFocus = FocusNode(debugLabel: 'MaidAgent input');

  List<MaidAgentSession> _sessions = const [];
  Map<String, String> _hostErrors = const {};
  bool _scanning = false;
  String? _scanError;
  String _query = '';
  var _filter = _SessionFilter.all;
  final Set<String> _pinnedIds = {};
  final Set<String> _collapsedHosts = {};
  String? _selectedId;
  String _serverSignature = '';
  Timer? _scanTimer;

  var _activePane = _WorkspacePane.session;
  String? _detailError;
  bool _detailLoading = false;
  List<MaidAgentEvent> _events = const [];
  String _terminalRaw = '';
  MaidAgentTerminalParse? _terminalParsed;
  int _cursor = 0;
  int _detailGeneration = 0;
  Timer? _terminalTimer;
  bool _capturing = false;

  MaidAgentGitStatus? _gitStatus;
  int _filesPanelKey = 0;

  List<MaidAgentFileEntry> _suggestions = const [];
  int _suggestionIndex = 0;
  Timer? _completeDebounce;
  bool _sending = false;
  final List<(String, String)> _uploaded = [];
  final Map<String, String> _draftsBySession = {};
  final Map<String, List<String>> _sentHistoryBySession = {};
  final Map<String, List<MaidAgentQueuedPrompt>> _queueBySession = {};
  final Map<String, MaidAgentStatus> _lastStatusBySession = {};
  StreamSubscription<String>? _structuredSub;
  int _queueSeq = 0;

  MaidAgentService get _service => ref.read(maidAgentServiceProvider);

  @override
  void initState() {
    super.initState();
    _structuredSub = _service.structuredChanges.listen(_onStructuredChange);
    _scanTimer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (!_scanning && mounted) unawaited(_scan(silent: true));
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_scan());
    });
  }

  @override
  void dispose() {
    _structuredSub?.cancel();
    _scanTimer?.cancel();
    _stopDetail();
    _completeDebounce?.cancel();
    _input.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  void _onStructuredChange(String sessionId) {
    if (!mounted) return;
    final updated = _service.structuredRuntime.sessionById(sessionId);
    MaidAgentQueuedPrompt? nextQueued;
    if (updated != null) {
      final prev = _lastStatusBySession[sessionId];
      _lastStatusBySession[sessionId] = updated.status;
      if (prev == MaidAgentStatus.running &&
          updated.status == MaidAgentStatus.idle) {
        final queue = _queueBySession[sessionId];
        if (queue != null && queue.isNotEmpty) {
          nextQueued = queue.removeAt(0);
        }
      }
    }
    setState(() {
      if (updated == null) {
        _sessions = _sessions.where((s) => s.id != sessionId).toList();
      } else {
        final idx = _sessions.indexWhere((s) => s.id == sessionId);
        if (idx >= 0) {
          final copy = [..._sessions];
          copy[idx] = updated;
          _sessions = copy;
        } else {
          _sessions = [updated, ..._sessions];
        }
      }
      if (_selectedId == sessionId) {
        if (updated == null) {
          _selectedId = null;
          _events = const [];
        } else {
          _events = _service.structuredTimeline(updated);
          _detailLoading = false;
        }
      }
    });
    if (updated != null && nextQueued != null) {
      unawaited(_sendToSession(updated, nextQueued.text));
    }
  }

  void _stopDetail() {
    _detailGeneration++;
    _terminalTimer?.cancel();
    _terminalTimer = null;
  }

  Future<void> _scan({bool silent = false}) async {
    if (_scanning) return;
    if (!silent) {
      setState(() {
        _scanning = true;
        _scanError = null;
      });
    } else {
      _scanning = true;
    }
    try {
      final servers =
          ref.read(serversProvider).asData?.value ?? const <Server>[];
      final result = await _service.scan(servers);
      if (!mounted) return;
      final toAutoDispatch = <(MaidAgentSession, MaidAgentQueuedPrompt)>[];
      for (final session in result.sessions) {
        final prev = _lastStatusBySession[session.id];
        _lastStatusBySession[session.id] = session.status;
        if (prev == MaidAgentStatus.running &&
            session.status == MaidAgentStatus.idle) {
          final queue = _queueBySession[session.id];
          if (queue != null && queue.isNotEmpty) {
            toAutoDispatch.add((session, queue.removeAt(0)));
          }
        }
      }
      setState(() {
        _sessions = result.sessions;
        _hostErrors = result.hostErrors;
        _scanning = false;
        if (_selectedId != null &&
            !_sessions.any((session) => session.id == _selectedId)) {
          _stopDetail();
          _selectedId = null;
          _gitStatus = null;
        }
      });
      for (final (session, item) in toAutoDispatch) {
        unawaited(_sendToSession(session, item.text));
      }
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _scanning = false;
        _scanError = '$error';
      });
    }
  }

  MaidAgentSession? get _selected =>
      _sessions.where((session) => session.id == _selectedId).firstOrNull;

  void _select(MaidAgentSession? session) {
    final previousId = _selectedId;
    if (previousId != null) {
      final draft = _input.text;
      if (draft.isEmpty) {
        _draftsBySession.remove(previousId);
      } else {
        _draftsBySession[previousId] = draft;
      }
    }
    _stopDetail();
    _completeDebounce?.cancel();
    final restoredDraft = session == null
        ? ''
        : (_draftsBySession[session.id] ?? '');
    setState(() {
      _selectedId = session?.id;
      _activePane = _WorkspacePane.session;
      _detailError = null;
      _detailLoading = session != null;
      _events = const [];
      _terminalRaw = '';
      _terminalParsed = null;
      _gitStatus = null;
      _cursor = 0;
      _suggestions = const [];
      _suggestionIndex = 0;
      _uploaded.clear();
      _input.value = TextEditingValue(
        text: restoredDraft,
        selection: TextSelection.collapsed(offset: restoredDraft.length),
      );
    });
    if (session == null) return;
    final generation = ++_detailGeneration;
    unawaited(_loadGitStatus(session, generation));
    if (session.isStructured) {
      final initial = _service.structuredTimeline(session);
      if (initial.isNotEmpty) {
        setState(() {
          _events = initial;
          _detailLoading = false;
        });
      }
      unawaited(_loadStructuredTranscript(session, generation));
    } else if (session.source == MaidAgentSource.daemon) {
      unawaited(_pollDaemon(session, generation));
    } else {
      _terminalTimer = Timer.periodic(
        const Duration(milliseconds: 450),
        (_) => unawaited(_captureTerminal(session, generation)),
      );
      unawaited(_captureTerminal(session, generation));
    }
  }

  Future<void> _loadStructuredTranscript(
    MaidAgentSession session,
    int generation,
  ) async {
    try {
      final events = await _service.loadStructuredTranscript(session);
      if (!mounted || generation != _detailGeneration) return;
      setState(() {
        _events = events;
        _detailLoading = false;
        _detailError = null;
      });
    } catch (error) {
      if (!mounted || generation != _detailGeneration) return;
      setState(() {
        _detailLoading = false;
        _detailError = '$error';
      });
    }
  }

  Future<void> _loadGitStatus(MaidAgentSession session, int generation) async {
    try {
      final status = await _service.gitStatus(session);
      if (!mounted || generation != _detailGeneration) return;
      setState(() => _gitStatus = status);
    } catch (_) {
      // Best-effort badge metadata; the Changes panel handles explicit errors.
    }
  }

  Future<void> _captureTerminal(
    MaidAgentSession session,
    int generation,
  ) async {
    if (_capturing) return;
    _capturing = true;
    try {
      final raw = await _service.captureTerminal(session);
      if (!mounted || generation != _detailGeneration || raw == null) return;
      if (raw == _terminalRaw) {
        if (_detailLoading) setState(() => _detailLoading = false);
        return;
      }
      final parsed = parseMaidAgentTerminal(raw);
      setState(() {
        _terminalRaw = raw;
        _terminalParsed = parsed;
        _detailLoading = false;
        _detailError = null;
      });
    } catch (error) {
      if (!mounted || generation != _detailGeneration) return;
      setState(() {
        _detailLoading = false;
        _detailError = '$error';
      });
    } finally {
      _capturing = false;
    }
  }

  Future<void> _pollDaemon(MaidAgentSession session, int generation) async {
    while (mounted && generation == _detailGeneration) {
      try {
        final page = await _service.daemonEvents(
          session,
          since: _cursor,
          wait: const Duration(seconds: 8),
        );
        if (!mounted || generation != _detailGeneration) return;
        _applyDaemonPage(page);
      } catch (error) {
        if (!mounted || generation != _detailGeneration) return;
        setState(() {
          _detailLoading = false;
          _detailError = '$error';
        });
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    }
  }

  void _applyDaemonPage(MaidAgentEventPage page) {
    var terminalRaw = _terminalRaw;
    var terminalParsed = _terminalParsed;
    final events = [..._events];
    for (final event in page.events) {
      if (event.kind == MaidAgentEventKind.terminal) {
        terminalRaw = event.text;
        terminalParsed = parseMaidAgentTerminal(event.text);
      } else {
        events.add(event);
      }
    }
    if (events.length > 200) {
      events.removeRange(0, events.length - 200);
    }
    setState(() {
      _terminalRaw = terminalRaw;
      _terminalParsed = terminalParsed;
      _events = events;
      _cursor = page.cursor;
      _detailLoading = false;
      _detailError = null;
    });
  }

  Future<void> _send([String? overrideText]) async {
    final session = _selected;
    if (session == null || _sending) return;
    final text = overrideText ?? _input.text;
    if (text.trim().isEmpty) return;
    setState(() => _sending = true);
    try {
      await _sendToSession(session, text);
      if (!mounted) return;
      if (overrideText == null) {
        _input.clear();
        _draftsBySession.remove(session.id);
      }
      _dismissSuggestions();
      if (_activePane != _WorkspacePane.session) {
        setState(() => _activePane = _WorkspacePane.session);
      }
    } catch (error) {
      _showError(error);
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _sendToSession(MaidAgentSession session, String text) async {
    await _service.sendInput(session, text);
    final trimmed = text.trim();
    if (trimmed.isNotEmpty) {
      final history = _sentHistoryBySession.putIfAbsent(session.id, () => []);
      if (history.isEmpty || history.first != trimmed) {
        history.insert(0, trimmed);
        if (history.length > 50) history.removeLast();
      }
    }
    if (mounted &&
        session.source != MaidAgentSource.daemon &&
        session.id == _selectedId) {
      unawaited(_captureTerminal(session, _detailGeneration));
    }
  }

  void _enqueuePrompt(MaidAgentSession session, String text) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) return;
    setState(() {
      _queueBySession
          .putIfAbsent(session.id, () => [])
          .add(MaidAgentQueuedPrompt(id: 'q-${++_queueSeq}', text: trimmed));
      _draftsBySession.remove(session.id);
    });
  }

  void _sendQueuedNow(MaidAgentSession session, String id) {
    final queue = _queueBySession[session.id];
    if (queue == null) return;
    final index = queue.indexWhere((item) => item.id == id);
    if (index < 0) return;
    final item = queue.removeAt(index);
    setState(() {});
    unawaited(_send(item.text));
  }

  void _editQueued(MaidAgentSession session, String id) {
    final queue = _queueBySession[session.id];
    if (queue == null) return;
    final index = queue.indexWhere((item) => item.id == id);
    if (index < 0) return;
    final item = queue.removeAt(index);
    setState(() {
      _input.value = TextEditingValue(
        text: item.text,
        selection: TextSelection.collapsed(offset: item.text.length),
      );
      _draftsBySession[session.id] = item.text;
    });
    _inputFocus.requestFocus();
  }

  void _cancelQueued(MaidAgentSession session, String id) {
    final queue = _queueBySession[session.id];
    if (queue == null) return;
    setState(() => queue.removeWhere((item) => item.id == id));
  }

  Future<void> _sendKey(String key) async {
    final session = _selected;
    if (session == null) return;
    try {
      await _service.sendKeys(session, [key]);
      if (session.source != MaidAgentSource.daemon && mounted) {
        unawaited(_captureTerminal(session, _detailGeneration));
      }
    } catch (error) {
      _showError(error);
    }
  }

  Future<void> _uploadBytes(
    MaidAgentSession session,
    String name,
    Uint8List bytes,
  ) async {
    try {
      final path = await _service.upload(session, name, bytes);
      if (!mounted) return;
      setState(() {
        _uploaded.add((name, path));
        _insertText(path);
        if (_activePane == _WorkspacePane.files) _filesPanelKey++;
      });
    } catch (error) {
      _showError(error);
    }
  }

  void _insertText(String value) {
    final current = _input.text;
    final separator =
        current.isEmpty || current.endsWith(' ') || current.endsWith('\n')
        ? ''
        : ' ';
    final next = '$current$separator$value';
    _input.value = TextEditingValue(
      text: next,
      selection: TextSelection.collapsed(offset: next.length),
    );
    _inputFocus.requestFocus();
  }

  void _onInputChanged(String text) {
    _completeDebounce?.cancel();
    final session = _selected;
    if (session == null) return;
    if (text.isEmpty) {
      _draftsBySession.remove(session.id);
    } else {
      _draftsBySession[session.id] = text;
    }
    // Keep top-level `/command` free for the slash command picker.
    if (text.startsWith('/') && !text.contains(' ') && !text.contains('\n')) {
      final hasSecondSlash = text.indexOf('/', 1) >= 0;
      if (!hasSecondSlash) {
        _dismissSuggestions();
        return;
      }
    }
    final selection = _input.selection;
    final cursor = selection.isValid
        ? selection.baseOffset.clamp(0, text.length)
        : text.length;
    final before = text.substring(0, cursor);
    final match = RegExp(r'([^\s]*)$').firstMatch(before);
    final rawToken = match?.group(1) ?? '';
    final query = rawToken.startsWith('@') ? rawToken.substring(1) : rawToken;
    final wantsCompletion =
        query.isNotEmpty &&
        (query.contains('/') ||
            query.startsWith('.') ||
            rawToken.startsWith('@'));
    if (!wantsCompletion) {
      _dismissSuggestions();
      return;
    }
    _completeDebounce = Timer(const Duration(milliseconds: 180), () async {
      try {
        final entries = await _service.complete(session, query);
        if (!mounted || _selectedId != session.id) return;
        setState(() {
          _suggestions = entries;
          _suggestionIndex = 0;
        });
      } catch (_) {
        // Best-effort completion.
      }
    });
  }

  void _dismissSuggestions() {
    _completeDebounce?.cancel();
    if (_suggestions.isEmpty && _suggestionIndex == 0) return;
    if (mounted) {
      setState(() {
        _suggestions = const [];
        _suggestionIndex = 0;
      });
    }
  }

  void _moveSuggestion(int delta) {
    if (_suggestions.isEmpty) return;
    setState(() {
      final next = (_suggestionIndex + delta) % _suggestions.length;
      _suggestionIndex = next < 0 ? next + _suggestions.length : next;
    });
  }

  void _acceptSuggestion(MaidAgentFileEntry entry) {
    final text = _input.text;
    final selection = _input.selection;
    final cursor = selection.isValid
        ? selection.baseOffset.clamp(0, text.length)
        : text.length;
    final before = text.substring(0, cursor);
    final match = RegExp(r'([^\s]*)$').firstMatch(before);
    final rawToken = match?.group(1) ?? '';
    final start = cursor - rawToken.length;
    final prefix = rawToken.startsWith('@') ? '@' : '';
    final inserted = '$prefix${entry.path}${entry.isDir ? '/' : ''}';
    final next = text.substring(0, start) + inserted + text.substring(cursor);
    _input.value = TextEditingValue(
      text: next,
      selection: TextSelection.collapsed(offset: start + inserted.length),
    );
    _dismissSuggestions();
    _inputFocus.requestFocus();
  }

  Future<void> _showNewSessionDialog({int? initialServerId}) async {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final recentCwds = <String>{
      if (_selected?.cwd?.isNotEmpty == true) _selected!.cwd!,
      for (final s in _sessions)
        if (s.cwd?.isNotEmpty == true) s.cwd!,
    }.toList();

    final request = await showMaidAgentNewSessionDialog(
      context,
      servers: servers,
      initialServerId: initialServerId ?? _selected?.serverId,
      initialCwd: _selected?.cwd,
      recentCwds: recentCwds,
    );
    if (request == null || !mounted) return;

    try {
      final created = await _service.start(
        serverId: request.serverId,
        kind: request.kind,
        cwd: request.cwd,
        title: request.title,
        worktreeBranch: request.worktreeBranch,
        backend: request.backend,
        permissionMode: request.permissionMode,
        model: request.model,
      );
      if (!mounted) return;
      if (created != null) {
        setState(() {
          if (!_sessions.any((s) => s.id == created.id)) {
            _sessions = [created, ..._sessions];
          }
        });
        _select(created);
        if (request.initialPrompt != null &&
            request.initialPrompt!.isNotEmpty) {
          unawaited(_send(request.initialPrompt));
        }
        return;
      }
      await _scan();
      if (!mounted) return;
      final match = _sessions
          .where(
            (session) =>
                session.kind == request.kind &&
                session.managed &&
                (request.serverId == null
                    ? session.source == MaidAgentSource.local
                    : session.serverId == request.serverId) &&
                (session.cwd == request.cwd || session.cwd == null),
          )
          .firstOrNull;
      if (match != null) {
        _select(match);
        if (request.initialPrompt != null &&
            request.initialPrompt!.isNotEmpty) {
          // Give the TUI CLI a moment to initialize its input prompt.
          unawaited(
            Future<void>.delayed(const Duration(milliseconds: 900), () {
              if (mounted && _selectedId == match.id) {
                unawaited(_send(request.initialPrompt));
              }
            }),
          );
        }
      }
    } catch (error) {
      _showError(error);
    }
  }

  Future<void> _deleteSession(MaidAgentSession session) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text('agentHostDelete'.tr()),
        content: Text('agentHostDeleteConfirm'.tr(args: [session.title])),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogContext).pop(false),
            child: Text('agentHostCancel'.tr()),
          ),
          FilledButton(
            onPressed: () => Navigator.of(dialogContext).pop(true),
            child: Text('agentHostDelete'.tr()),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    try {
      await _service.delete(session);
      if (!mounted) return;
      _pinnedIds.remove(session.id);
      if (_selectedId == session.id) _select(null);
      await _scan();
    } catch (error) {
      _showError(error);
    }
  }

  Future<void> _previewAttachment(MaidAgentSession session, String path) async {
    try {
      final preview = await _service.preview(session, path);
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (dialogContext) => AlertDialog(
          title: Text(preview.name),
          content: SizedBox(
            width: 560,
            height: 420,
            child: switch (preview.kind) {
              'image' when preview.bytes != null => InteractiveViewer(
                child: Image.memory(preview.bytes!, fit: BoxFit.contain),
              ),
              'text' => SingleChildScrollView(
                child: SelectableText(
                  preview.text ?? '',
                  style: Theme.of(dialogContext).textTheme.bodySmall
                      ?.copyWith(fontFamily: MaidKitFonts.mono),
                ),
              ),
              _ => const Center(child: Text('Binary file')),
            },
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(),
              child: Text('agentHostClose'.tr()),
            ),
          ],
        ),
      );
    } catch (error) {
      _showError(error);
    }
  }

  void _showError(Object error) {
    if (!mounted) return;
    ScaffoldMessenger.maybeOf(context)
        ?.showSnackBar(SnackBar(content: Text('$error')));
  }

  void _togglePin(MaidAgentSession session) {
    setState(() {
      if (!_pinnedIds.add(session.id)) {
        _pinnedIds.remove(session.id);
      }
    });
  }

  void _syncSignature(List<Server> servers, List<SshSessionInfo> sessions) {
    final connected = {
      for (final session in sessions)
        if (session.status == SessionStatus.connected) session.serverId,
    };
    final signature = servers
        .map(
          (s) =>
              '${s.id}:${s.hasMaidCafeTerminalRoute}:${s.connectionType}:${connected.contains(s.id)}',
        )
        .join(',');
    if (signature == _serverSignature) return;
    _serverSignature = signature;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_scan(silent: true));
    });
  }

  bool _matchesFilter(MaidAgentSession session) => switch (_filter) {
    _SessionFilter.all => true,
    _SessionFilter.active => session.status == MaidAgentStatus.running,
    _SessionFilter.attention =>
      session.status == MaidAgentStatus.waiting ||
          session.status == MaidAgentStatus.idle,
    _SessionFilter.exited => session.status == MaidAgentStatus.exited,
  };

  @override
  Widget build(BuildContext context) {
    // Keep the app-wide agent status watcher alive while the Coding Agents tab
    // is mounted; MaidKit keeps all tabs mounted across switches.
    ref.watch(maidAgentStatusWatcherProvider);
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];
    final sessions =
        ref.watch(sessionsProvider).asData?.value ?? const <SshSessionInfo>[];
    ref.watch(maidAgentServiceProvider);
    _syncSignature(servers, sessions);
    final selected = _selected;
    return Padding(
      padding: const EdgeInsets.all(MaidKitSpace.sm),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final narrow = constraints.maxWidth < 720;
          final sidebar = _buildSidebar(context, narrow: narrow);
          final detail = selected == null
              ? _buildEmptyDetail(context)
              : _buildDetail(context, selected, servers, narrow: narrow);
          if (narrow) {
            return selected == null
                ? sidebar
                : Column(children: [Expanded(child: detail)]);
          }
          return Row(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              SizedBox(width: 300, child: sidebar),
              const SizedBox(width: MaidKitSpace.sm),
              Expanded(child: detail),
            ],
          );
        },
      ),
    );
  }

  Widget _buildSidebar(BuildContext context, {required bool narrow}) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final query = _query.trim().toLowerCase();
    final attentionCount = _sessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    final activeCount = _sessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;

    final filtered = [
      for (final session in _sessions)
        if (_matchesFilter(session) &&
            (query.isEmpty ||
                session.title.toLowerCase().contains(query) ||
                session.hostName.toLowerCase().contains(query) ||
                (session.cwd?.toLowerCase().contains(query) ?? false) ||
                maidAgentDisplayName(session.kind)
                    .toLowerCase()
                    .contains(query)))
          session,
    ];

    final pinned = [
      for (final session in filtered)
        if (_pinnedIds.contains(session.id)) session,
    ];
    final unpinned = [
      for (final session in filtered)
        if (!_pinnedIds.contains(session.id)) session,
    ];

    final grouped = <String, (int?, List<MaidAgentSession>)>{};
    for (final session in unpinned) {
      final bucket = grouped.putIfAbsent(
        session.hostName,
        () => (session.serverId, <MaidAgentSession>[]),
      );
      bucket.$2.add(session);
    }

    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      padding: const EdgeInsets.all(MaidKitSpace.sm),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              Icon(Symbols.hub, size: 18, color: scheme.primary),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: Text(
                  'agentHostTitle'.tr(),
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              IconButton(
                tooltip: 'agentHostRefresh'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: _scanning ? null : () => unawaited(_scan()),
                icon: _scanning
                    ? const SizedBox(
                        width: 16,
                        height: 16,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Symbols.refresh, size: 18),
              ),
              IconButton.filledTonal(
                tooltip: 'agentHostNew'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () => unawaited(_showNewSessionDialog()),
                icon: const Icon(Symbols.add, size: 18),
              ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.sm),
          TextField(
            decoration: InputDecoration(
              hintText: 'agentHostSearch'.tr(),
              prefixIcon: const Icon(Symbols.search, size: 18),
              isDense: true,
              contentPadding: const EdgeInsets.symmetric(
                horizontal: MaidKitSpace.md,
                vertical: MaidKitSpace.sm,
              ),
            ),
            onChanged: (value) => setState(() => _query = value),
          ),
          const SizedBox(height: MaidKitSpace.sm),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: [
                _FilterChip(
                  label: 'agentHostFilterAll'.tr(),
                  count: _sessions.length,
                  selected: _filter == _SessionFilter.all,
                  onTap: () => setState(() => _filter = _SessionFilter.all),
                ),
                _FilterChip(
                  label: 'agentHostFilterActive'.tr(),
                  count: activeCount,
                  selected: _filter == _SessionFilter.active,
                  onTap: () => setState(() => _filter = _SessionFilter.active),
                ),
                _FilterChip(
                  label: 'agentHostFilterAttention'.tr(),
                  count: attentionCount,
                  highlight: attentionCount > 0,
                  selected: _filter == _SessionFilter.attention,
                  onTap: () =>
                      setState(() => _filter = _SessionFilter.attention),
                ),
                _FilterChip(
                  label: 'agentHostFilterExited'.tr(),
                  selected: _filter == _SessionFilter.exited,
                  onTap: () => setState(() => _filter = _SessionFilter.exited),
                ),
              ],
            ),
          ),
          if (_scanError != null)
            Padding(
              padding: const EdgeInsets.only(top: MaidKitSpace.xs),
              child: Text(
                _scanError!,
                style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
              ),
            ),
          if (_hostErrors.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: MaidKitSpace.xs),
              child: Text(
                _hostErrors.entries
                    .map((entry) => '${entry.key}: ${entry.value}')
                    .join('\n'),
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          const SizedBox(height: MaidKitSpace.sm),
          Expanded(
            child: filtered.isEmpty
                ? MaidKitEmptyState(
                    compact: true,
                    icon: Symbols.hub,
                    title: _sessions.isEmpty
                        ? 'agentHostEmpty'.tr()
                        : 'agentHostFilterEmpty'.tr(),
                    description: _sessions.isEmpty
                        ? 'agentHostEmptyHint'.tr()
                        : null,
                    action: _sessions.isEmpty
                        ? FilledButton.tonalIcon(
                            onPressed: () => unawaited(_showNewSessionDialog()),
                            icon: const Icon(Symbols.add, size: 16),
                            label: Text('agentHostNew'.tr()),
                          )
                        : TextButton(
                            onPressed: () => setState(() {
                              _filter = _SessionFilter.all;
                              _query = '';
                            }),
                            child: Text('agentHostFilterAll'.tr()),
                          ),
                  )
                : ListView(
                    padding: EdgeInsets.zero,
                    children: [
                      if (pinned.isNotEmpty) ...[
                        _SidebarSectionHeader(
                          label: 'agentHostPinned'.tr(),
                          count: pinned.length,
                        ),
                        for (final session in pinned)
                          _SessionTile(
                            session: session,
                            selected: session.id == _selectedId,
                            pinned: true,
                            onTap: () => _select(session),
                            onTogglePin: () => _togglePin(session),
                          ),
                      ],
                      for (final entry in grouped.entries) ...[
                        _SidebarSectionHeader(
                          label: entry.key,
                          count: entry.value.$2.length,
                          collapsed: _collapsedHosts.contains(entry.key),
                          onToggleCollapse: () => setState(() {
                            if (!_collapsedHosts.add(entry.key)) {
                              _collapsedHosts.remove(entry.key);
                            }
                          }),
                          onAdd: () => unawaited(
                            _showNewSessionDialog(
                              initialServerId: entry.value.$1,
                            ),
                          ),
                        ),
                        if (!_collapsedHosts.contains(entry.key))
                          for (final session in entry.value.$2)
                            _SessionTile(
                              session: session,
                              selected: session.id == _selectedId,
                              pinned: false,
                              onTap: () => _select(session),
                              onTogglePin: () => _togglePin(session),
                            ),
                      ],
                    ],
                  ),
          ),
        ],
      ),
    );
  }

  Widget _buildEmptyDetail(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final running = _sessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;
    final attention = _sessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              MaidKitEmptyState(
                icon: Symbols.hub,
                title: _sessions.isEmpty
                    ? 'agentHostEmpty'.tr()
                    : 'agentHostOverviewTitle'.tr(),
                description: _sessions.isEmpty
                    ? 'agentHostEmptyDetail'.tr()
                    : 'agentHostOverviewSummary'.tr(
                        namedArgs: {
                          'total': '${_sessions.length}',
                          'running': '$running',
                          'attention': '$attention',
                        },
                      ),
                action: FilledButton.tonalIcon(
                  onPressed: () => unawaited(_showNewSessionDialog()),
                  icon: const Icon(Symbols.add, size: 16),
                  label: Text('agentHostNew'.tr()),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _buildDetail(
    BuildContext context,
    MaidAgentSession session,
    List<Server> servers, {
    required bool narrow,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final server = session.serverId == null
        ? null
        : servers.where((s) => s.id == session.serverId).firstOrNull;
    final definition = maidAgentDefinition(session.kind);
    final parsed = _terminalParsed;
    final terminalImages = parsed?.images ?? const <MaidAgentImage>[];
    final terminalText = parsed?.displayText.trim() ?? '';
    final hasTerminal = terminalText.isNotEmpty;
    final hasEvents = _events.isNotEmpty;
    final interactive = session.isInteractive;
    final hasTmux =
        session.tmuxSession != null && session.tmuxSession!.isNotEmpty;
    final changesCount = _gitStatus?.files.length ?? 0;

    return Container(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      padding: const EdgeInsets.all(MaidKitSpace.sm),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              if (narrow)
                IconButton(
                  tooltip: 'agentHostBack'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => _select(null),
                  icon: const Icon(Symbols.arrow_back),
                ),
              Icon(_agentIcon(session.kind), size: 20, color: scheme.primary),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Flexible(
                          child: Text(
                            session.title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: theme.textTheme.titleSmall?.copyWith(
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ),
                        const SizedBox(width: MaidKitSpace.xs),
                        _StatusPill(status: session.status),
                      ],
                    ),
                    const SizedBox(height: 2),
                    Wrap(
                      spacing: MaidKitSpace.xs,
                      runSpacing: 2,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Text(
                          '${definition.name} · ${session.hostName}',
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                          ),
                        ),
                        _MetaTag(
                          icon: session.isStructured
                              ? Symbols.view_agenda
                              : Symbols.terminal,
                          label: session.isStructured ? 'JSON' : 'tmux',
                        ),
                        if (session.model?.isNotEmpty == true)
                          _MetaTag(
                            icon: Symbols.auto_awesome,
                            label: session.model!,
                          ),
                        if (_gitStatus?.isGitRepo == true &&
                            _gitStatus?.branch != null)
                          _MetaTag(
                            icon: Symbols.account_tree,
                            label: _gitStatus!.isWorktree
                                ? '${_gitStatus!.branch!} · wt'
                                : _gitStatus!.branch!,
                          ),
                        if (session.cwd?.isNotEmpty == true)
                          InkWell(
                            borderRadius: BorderRadius.circular(
                              MaidKitRadius.xs,
                            ),
                            onTap: () {
                              Clipboard.setData(
                                ClipboardData(text: session.cwd!),
                              );
                            },
                            child: Tooltip(
                              message: 'agentHostCopyPath'.tr(),
                              child: _MetaTag(
                                icon: Symbols.folder,
                                label: _shortPath(session.cwd!),
                              ),
                            ),
                          ),
                      ],
                    ),
                  ],
                ),
              ),
              if (interactive && session.status == MaidAgentStatus.running)
                IconButton(
                  tooltip: 'agentHostInterrupt'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => unawaited(_sendKey('C-c')),
                  icon: Icon(
                    Symbols.stop_circle,
                    size: 18,
                    color: scheme.error,
                  ),
                ),
              if (server != null && hasTmux)
                IconButton(
                  tooltip: 'agentHostAttachTerminal'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => ref
                      .read(terminalTabsProvider.notifier)
                      .openTmuxSession(
                        server,
                        sessionName: session.tmuxSession!,
                      ),
                  icon: const Icon(Symbols.open_in_new, size: 18),
                ),
              IconButton(
                tooltip: 'agentHostRefresh'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () => _select(session),
                icon: const Icon(Symbols.refresh, size: 18),
              ),
              if (session.managed)
                IconButton(
                  tooltip: 'agentHostDelete'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => _deleteSession(session),
                  icon: const Icon(Symbols.delete_outline, size: 18),
                ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.sm),
          Row(
            children: [
              SegmentedButton<_WorkspacePane>(
                showSelectedIcon: false,
                style: ButtonStyle(
                  visualDensity: VisualDensity.compact,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  textStyle: WidgetStatePropertyAll(
                    theme.textTheme.labelMedium,
                  ),
                ),
                segments: [
                  ButtonSegment(
                    value: _WorkspacePane.session,
                    icon: const Icon(Symbols.terminal, size: 15),
                    label: Text('agentHostTabSession'.tr()),
                  ),
                  ButtonSegment(
                    value: _WorkspacePane.changes,
                    icon: const Icon(Symbols.difference, size: 15),
                    label: Text(
                      changesCount > 0
                          ? '${'agentHostTabChanges'.tr()} ($changesCount)'
                          : 'agentHostTabChanges'.tr(),
                    ),
                  ),
                  ButtonSegment(
                    value: _WorkspacePane.files,
                    icon: const Icon(Symbols.folder, size: 15),
                    label: Text('agentHostFiles'.tr()),
                  ),
                ],
                selected: {_activePane},
                onSelectionChanged: (selection) {
                  if (selection.isEmpty) return;
                  setState(() => _activePane = selection.first);
                },
              ),
              const Spacer(),
              if (_activePane == _WorkspacePane.session && hasTerminal)
                IconButton(
                  tooltip: 'agentHostCopyOutput'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: terminalText));
                  },
                  icon: const Icon(Symbols.content_copy, size: 16),
                ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.sm),
          Expanded(
            child: switch (_activePane) {
              _WorkspacePane.session => _buildTimeline(
                context,
                session,
                hasTerminal,
                hasEvents,
                terminalText,
                terminalImages,
              ),
              _WorkspacePane.changes => MaidAgentDiffPanel(
                key: ValueKey('diff:${session.id}'),
                session: session,
                service: _service,
                initialStatus: _gitStatus,
                onStatusLoaded: (status) {
                  if (mounted && _selectedId == session.id) {
                    setState(() => _gitStatus = status);
                  }
                },
                onMentionPath: (mention) {
                  _insertText(mention);
                },
                onAskReview: (path) {
                  final prompt = path == null
                      ? 'Review the current git diff and point out any bugs or regressions.'
                      : 'Review the git diff for @$path and point out any bugs or regressions.';
                  _insertText(prompt);
                  setState(() => _activePane = _WorkspacePane.session);
                },
              ),
              _WorkspacePane.files => MaidAgentFilesPanel(
                key: ValueKey('files:${session.id}:$_filesPanelKey'),
                session: session,
                service: _service,
                expand: true,
                onUploaded: (path) {
                  if (!mounted) return;
                  _insertText(path);
                },
                onMentionPath: (mention) {
                  _insertText(mention);
                },
              ),
            },
          ),
          const SizedBox(height: MaidKitSpace.xs),
          if (!interactive)
            Padding(
              padding: const EdgeInsets.only(bottom: MaidKitSpace.xs),
              child: Text(
                'agentHostReadOnly'.tr(),
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          MaidAgentComposer(
            controller: _input,
            focusNode: _inputFocus,
            enabled: interactive,
            sending: _sending,
            sessionStatus: session.status,
            suggestions: _suggestions,
            suggestionIndex: _suggestionIndex,
            sentHistory: _sentHistoryBySession[session.id] ?? const [],
            queuedPrompts: _queueBySession[session.id] ?? const [],
            diffAdditions: _gitStatus?.totalAdditions ?? 0,
            diffDeletions: _gitStatus?.totalDeletions ?? 0,
            hasDiffChanges: _gitStatus?.hasChanges == true,
            onOpenChanges: () =>
                setState(() => _activePane = _WorkspacePane.changes),
            onChanged: _onInputChanged,
            onSend: _send,
            onQuickSend: (text) => unawaited(_send(text)),
            onQueuePrompt: (text) => _enqueuePrompt(session, text),
            onSendQueuedNow: (id) => _sendQueuedNow(session, id),
            onEditQueued: (id) => _editQueued(session, id),
            onCancelQueued: (id) => _cancelQueued(session, id),
            onKey: _sendKey,
            onUploadFile: (name, bytes) =>
                unawaited(_uploadBytes(session, name, bytes)),
            onPasteFile: (text) => unawaited(
              _uploadBytes(
                session,
                'pasted-${DateTime.now().millisecondsSinceEpoch}.txt',
                Uint8List.fromList(utf8.encode(text)),
              ),
            ),
            onAcceptSuggestion: _acceptSuggestion,
            onDismissSuggestions: _dismissSuggestions,
            onMoveSuggestion: _moveSuggestion,
            attachments: _uploaded,
            onPreviewAttachment: (path) =>
                unawaited(_previewAttachment(session, path)),
            onRemoveAttachment: (path) {
              setState(() => _uploaded.removeWhere((item) => item.$2 == path));
            },
          ),
        ],
      ),
    );
  }

  Widget _buildTimeline(
    BuildContext context,
    MaidAgentSession session,
    bool hasTerminal,
    bool hasEvents,
    String terminalText,
    List<MaidAgentImage> terminalImages,
  ) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    if (_detailLoading && !hasTerminal && !hasEvents) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (!hasTerminal && !hasEvents) {
      return MaidKitEmptyState(
        compact: true,
        icon: session.isStructured ? Symbols.view_agenda : Symbols.terminal,
        title: session.isStructured
            ? 'agentHostStructuredReady'.tr()
            : 'agentHostWaiting'.tr(),
        description: session.isStructured
            ? 'agentHostStructuredReadyHint'.tr()
            : 'agentHostWaitingHint'.tr(),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (_detailError != null)
          Padding(
            padding: const EdgeInsets.only(bottom: MaidKitSpace.xs),
            child: Text(
              _detailError!,
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
            ),
          ),
        if (hasEvents)
          Expanded(
            flex: hasTerminal ? 1 : 2,
            child: MaidAgentTimeline(
              events: _events,
              isRunning: session.status == MaidAgentStatus.running,
            ),
          ),
        if (hasTerminal)
          Expanded(
            flex: hasEvents ? 2 : 1,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (terminalImages.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(bottom: MaidKitSpace.xs),
                    child: SizedBox(
                      height: 180,
                      child: ListView.separated(
                        scrollDirection: Axis.horizontal,
                        itemCount: terminalImages.length,
                        separatorBuilder: (_, _) =>
                            const SizedBox(width: MaidKitSpace.xs),
                        itemBuilder: (context, index) => MaidAgentImageCard(
                          image: terminalImages[index],
                          maxHeight: 180,
                        ),
                      ),
                    ),
                  ),
                Expanded(
                  child: ClipRRect(
                    borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                    child: AnsiLogView(
                      text: terminalText,
                      streaming: false,
                      borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                    ),
                  ),
                ),
              ],
            ),
          ),
      ],
    );
  }
}

IconData _agentIcon(MaidAgentKind kind) => switch (kind) {
  MaidAgentKind.codex => Symbols.terminal,
  MaidAgentKind.claude => Symbols.psychology,
  MaidAgentKind.antigravity => Symbols.rocket_launch,
  MaidAgentKind.opencode => Symbols.code,
  MaidAgentKind.pi => Symbols.calculate,
  MaidAgentKind.omp => Symbols.auto_awesome,
  MaidAgentKind.unknown => Symbols.smart_toy,
};

Color _statusColor(MaidAgentStatus status, ColorScheme scheme) =>
    switch (status) {
      MaidAgentStatus.running => scheme.primary,
      MaidAgentStatus.waiting => const Color(0xFFE6A23C),
      MaidAgentStatus.idle => scheme.tertiary,
      MaidAgentStatus.exited => scheme.outline,
      MaidAgentStatus.unknown => scheme.outlineVariant,
    };

String _statusLabel(MaidAgentStatus status) => switch (status) {
  MaidAgentStatus.running => 'agentHostStatusRunning'.tr(),
  MaidAgentStatus.waiting => 'agentHostStatusWaiting'.tr(),
  MaidAgentStatus.idle => 'agentHostStatusIdle'.tr(),
  MaidAgentStatus.exited => 'agentHostStatusExited'.tr(),
  MaidAgentStatus.unknown => 'agentHostStatusUnknown'.tr(),
};

String _shortPath(String path) {
  final trimmed = path.endsWith('/') && path.length > 1
      ? path.substring(0, path.length - 1)
      : path;
  final parts = trimmed.split('/').where((p) => p.isNotEmpty).toList();
  if (parts.length <= 2) return trimmed;
  return '…/${parts[parts.length - 2]}/${parts.last}';
}

class _FilterChip extends StatelessWidget {
  const _FilterChip({
    required this.label,
    required this.selected,
    required this.onTap,
    this.count,
    this.highlight = false,
  });

  final String label;
  final int? count;
  final bool selected;
  final bool highlight;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bg = selected
        ? scheme.primaryContainer
        : highlight
        ? const Color(0xFFE6A23C).withValues(alpha: 0.16)
        : scheme.surfaceContainerHigh;
    final fg = selected
        ? scheme.onPrimaryContainer
        : highlight
        ? const Color(0xFFE6A23C)
        : scheme.onSurfaceVariant;
    return Padding(
      padding: const EdgeInsets.only(right: MaidKitSpace.xs),
      child: InkWell(
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
          decoration: BoxDecoration(
            color: bg,
            borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                label,
                style: theme.textTheme.labelSmall?.copyWith(
                  color: fg,
                  fontWeight: selected || highlight ? FontWeight.w600 : null,
                ),
              ),
              if (count != null && count! > 0) ...[
                const SizedBox(width: 4),
                Text(
                  '$count',
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: fg,
                    fontFamily: MaidKitFonts.mono,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _SidebarSectionHeader extends StatelessWidget {
  const _SidebarSectionHeader({
    required this.label,
    required this.count,
    this.collapsed = false,
    this.onToggleCollapse,
    this.onAdd,
  });

  final String label;
  final int count;
  final bool collapsed;
  final VoidCallback? onToggleCollapse;
  final VoidCallback? onAdd;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.xs,
        MaidKitSpace.sm,
        0,
        MaidKitSpace.xs,
      ),
      child: Row(
        children: [
          Expanded(
            child: InkWell(
              borderRadius: BorderRadius.circular(MaidKitRadius.xs),
              onTap: onToggleCollapse,
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 2),
                child: Row(
                  children: [
                    if (onToggleCollapse != null)
                      Icon(
                        collapsed ? Symbols.chevron_right : Symbols.expand_more,
                        size: 14,
                        color: scheme.onSurfaceVariant,
                      ),
                    Flexible(
                      child: Text(
                        label.toUpperCase(),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.labelSmall?.copyWith(
                          fontWeight: FontWeight.w700,
                          letterSpacing: 1.0,
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ),
                    const SizedBox(width: 4),
                    Text(
                      '$count',
                      style: theme.textTheme.labelSmall?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                        color: scheme.onSurfaceVariant.withValues(alpha: 0.7),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
          if (onAdd != null)
            IconButton(
              tooltip: 'agentHostNew'.tr(),
              visualDensity: VisualDensity.compact,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints.tightFor(width: 24, height: 24),
              onPressed: onAdd,
              icon: Icon(Symbols.add, size: 15, color: scheme.onSurfaceVariant),
            ),
        ],
      ),
    );
  }
}

class _StatusPill extends StatelessWidget {
  const _StatusPill({required this.status});

  final MaidAgentStatus status;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final color = _statusColor(status, theme.colorScheme);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
      decoration: BoxDecoration(
        color: color.withValues(alpha: 0.14),
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 6,
            height: 6,
            decoration: BoxDecoration(color: color, shape: BoxShape.circle),
          ),
          const SizedBox(width: 4),
          Text(
            _statusLabel(status),
            style: theme.textTheme.labelSmall?.copyWith(
              color: color,
              fontWeight: FontWeight.w600,
            ),
          ),
        ],
      ),
    );
  }
}

class _MetaTag extends StatelessWidget {
  const _MetaTag({required this.icon, required this.label});

  final IconData icon;
  final String label;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.7),
        borderRadius: BorderRadius.circular(MaidKitRadius.xs),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 12, color: scheme.onSurfaceVariant),
          const SizedBox(width: 3),
          Text(
            label,
            style: theme.textTheme.labelSmall?.copyWith(
              fontFamily: MaidKitFonts.mono,
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ),
    );
  }
}

class _SessionTile extends StatelessWidget {
  const _SessionTile({
    required this.session,
    required this.selected,
    required this.pinned,
    required this.onTap,
    required this.onTogglePin,
  });

  final MaidAgentSession session;
  final bool selected;
  final bool pinned;
  final VoidCallback onTap;
  final VoidCallback onTogglePin;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final statusColor = _statusColor(session.status, scheme);
    final subtitle = session.cwd?.isNotEmpty == true
        ? _shortPath(session.cwd!)
        : (session.command ?? session.source.name);
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: Material(
        color: selected
            ? scheme.primaryContainer.withValues(alpha: 0.55)
            : Colors.transparent,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        child: InkWell(
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: MaidKitSpace.sm,
              vertical: MaidKitSpace.sm,
            ),
            child: Row(
              children: [
                Stack(
                  clipBehavior: Clip.none,
                  children: [
                    Icon(
                      _agentIcon(session.kind),
                      size: 18,
                      color: selected
                          ? scheme.primary
                          : scheme.onSurfaceVariant,
                    ),
                    Positioned(
                      right: -2,
                      bottom: -2,
                      child: Container(
                        width: 7,
                        height: 7,
                        decoration: BoxDecoration(
                          color: statusColor,
                          shape: BoxShape.circle,
                          border: Border.all(
                            color: scheme.surfaceContainerLow,
                            width: 1.2,
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        session.title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          fontWeight: selected ? FontWeight.w600 : null,
                        ),
                      ),
                      Text(
                        subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                          fontFamily: MaidKitFonts.mono,
                        ),
                      ),
                    ],
                  ),
                ),
                if (pinned || selected)
                  IconButton(
                    tooltip: pinned
                        ? 'agentHostUnpin'.tr()
                        : 'agentHostPin'.tr(),
                    visualDensity: VisualDensity.compact,
                    padding: EdgeInsets.zero,
                    constraints: const BoxConstraints.tightFor(
                      width: 24,
                      height: 24,
                    ),
                    onPressed: onTogglePin,
                    icon: Icon(
                      pinned ? Symbols.keep_off : Symbols.keep,
                      size: 14,
                      color: pinned ? scheme.primary : scheme.onSurfaceVariant,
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
