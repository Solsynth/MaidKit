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
import 'maidagent_draft_view.dart';
import 'maidagent_files_panel.dart';
import 'maidagent_folder_picker.dart';
import 'maidagent_models.dart';
import 'maidagent_providers.dart';
import 'maidagent_service.dart';
import 'maidagent_terminal.dart';
import 'maidagent_timeline.dart';
import 'maidagent_workspaces.dart';

enum _SessionFilter { all, active, attention, exited }

enum _WorkspacePane { session, changes, files }

/// Coding-agents control plane (Paseo-inspired):
/// - Host dropdown scopes the sidebar to one machine at a time (This device or
///   a configured server).
/// - Users track project folders as workspaces per host, or start a quick
///   `/tmp/maidagent-<random>` scratchpad conversation.
/// - Clicking "New" adds an unrecorded draft conversation to the sidebar with
///   agent and model unselected; sending the first message officially records
///   and launches the session.
class MaidAgentView extends ConsumerStatefulWidget {
  const MaidAgentView({super.key});

  @override
  ConsumerState<MaidAgentView> createState() => _MaidAgentViewState();
}

class _MaidAgentViewState extends ConsumerState<MaidAgentView> {
  final _input = TextEditingController();
  final _inputFocus = FocusNode(debugLabel: 'MaidAgent input');
  final _workspaceStore = MaidAgentWorkspaceStore();

  /// Active host shown in the sidebar (`local` or `server-<id>`).
  String _selectedHostKey = 'local';
  List<MaidAgentWorkspace> _workspaces = const [];
  final List<MaidAgentDraft> _drafts = [];
  String? _selectedDraftId;
  bool _launchingDraft = false;

  List<MaidAgentSession> _sessions = const [];
  Map<String, String> _hostErrors = const {};
  bool _scanning = false;
  String? _scanError;
  String _query = '';
  var _filter = _SessionFilter.all;
  final Set<String> _pinnedIds = {};
  final Set<String> _collapsedSections = {};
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
  final Map<String, MaidAgentCapabilities> _capabilitiesByKey = {};
  final Set<String> _probingCapabilities = {};
  StreamSubscription<String>? _structuredSub;
  int _queueSeq = 0;
  int _draftSeq = 0;

  MaidAgentService get _service => ref.read(maidAgentServiceProvider);

  @override
  void initState() {
    super.initState();
    _structuredSub = _service.structuredChanges.listen(_onStructuredChange);
    unawaited(_loadWorkspaces());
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

  Future<void> _loadWorkspaces() async {
    final loaded = await _workspaceStore.load();
    if (!mounted) return;
    setState(() => _workspaces = loaded);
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

  MaidAgentDraft? get _selectedDraft =>
      _drafts.where((d) => d.id == _selectedDraftId).firstOrNull;

  Server? _serverForHostKey(String hostKey, List<Server> servers) {
    if (!hostKey.startsWith('server-')) return null;
    final id = int.tryParse(hostKey.substring('server-'.length));
    if (id == null) return null;
    return servers.where((s) => s.id == id).firstOrNull;
  }

  String _hostDisplayName(String hostKey, List<Server> servers) {
    if (hostKey == 'local') return 'agentHostThisDevice'.tr();
    return _serverForHostKey(hostKey, servers)?.name ?? hostKey;
  }

  void _selectHost(String hostKey) {
    if (_selectedHostKey == hostKey) return;
    _stopDetail();
    setState(() {
      _selectedHostKey = hostKey;
      _selectedId = null;
      _selectedDraftId = null;
      _gitStatus = null;
      _events = const [];
      _terminalRaw = '';
      _terminalParsed = null;
    });
  }

  /// Creates an unrecorded draft conversation and immediately places it in the
  /// sidebar with agent and model unselected.
  void _createDraft({MaidAgentWorkspace? workspace}) {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final server = _serverForHostKey(_selectedHostKey, servers);
    final hostName = _hostDisplayName(_selectedHostKey, servers);
    final isScratchpad = workspace == null;
    final cwd = workspace?.path ?? generateScratchpadPath();
    final draft = MaidAgentDraft(
      id: 'draft-${++_draftSeq}',
      hostKey: _selectedHostKey,
      hostName: hostName,
      serverId: server?.id,
      workspaceId: workspace?.id,
      cwd: cwd,
      isScratchpad: isScratchpad,
      createdAt: DateTime.now(),
    );
    _stopDetail();
    setState(() {
      _drafts.insert(0, draft);
      _selectedDraftId = draft.id;
      _selectedId = null;
      _gitStatus = null;
    });
  }

  String _capKey(String hostKey, MaidAgentKind kind) => '$hostKey:${kind.name}';

  MaidAgentCapabilities? _capabilitiesFor(String hostKey, MaidAgentKind kind) {
    final key = _capKey(hostKey, kind);
    return _capabilitiesByKey[key] ??
        _service.cachedCapabilities(hostKey, kind);
  }

  /// Wakes/launches the agent CLI on [hostKey] to probe its actual models and
  /// reasoning efforts whenever a conversation or draft is focused.
  Future<void> _wakeCapabilities({
    required String hostKey,
    required int? serverId,
    required MaidAgentKind kind,
    String? cwd,
    bool forceRefresh = false,
  }) async {
    if (kind == MaidAgentKind.unknown) return;
    final key = _capKey(hostKey, kind);
    if (!forceRefresh && _probingCapabilities.contains(key)) return;
    final cached = _service.cachedCapabilities(hostKey, kind);
    if (!forceRefresh &&
        cached != null &&
        DateTime.now().difference(cached.loadedAt) <
            const Duration(minutes: 5)) {
      if (_capabilitiesByKey[key] != cached && mounted) {
        setState(() => _capabilitiesByKey[key] = cached);
      }
      _applyDefaultCapabilitiesToDraft(hostKey, kind, cached);
      return;
    }
    if (mounted) {
      setState(() => _probingCapabilities.add(key));
    }
    try {
      final caps = await _service.wakeAndProbeCapabilities(
        serverId: serverId,
        kind: kind,
        cwd: cwd,
        forceRefresh: forceRefresh,
      );
      if (!mounted) return;
      setState(() {
        _capabilitiesByKey[key] = caps;
        _probingCapabilities.remove(key);
      });
      _applyDefaultCapabilitiesToDraft(hostKey, kind, caps);
    } catch (_) {
      if (mounted) {
        setState(() => _probingCapabilities.remove(key));
      }
    }
  }

  void _applyDefaultCapabilitiesToDraft(
    String hostKey,
    MaidAgentKind kind,
    MaidAgentCapabilities caps,
  ) {
    final draft = _selectedDraft;
    if (draft == null || draft.hostKey != hostKey || draft.kind != kind) {
      return;
    }
    if (draft.model != null && draft.model!.trim().isNotEmpty) return;
    final defaultModel =
        caps.defaultModel ??
        (caps.models.isNotEmpty
            ? caps.models.first.id
            : (caps.available ? 'default' : null));
    if (defaultModel == null) return;
    final defaultEffort =
        draft.reasoningEffort ?? caps.defaultEffortForModel(defaultModel);
    _updateDraft(
      draft.copyWith(model: defaultModel, reasoningEffort: defaultEffort),
    );
  }

  void _selectDraft(MaidAgentDraft draft) {
    _stopDetail();
    setState(() {
      _selectedDraftId = draft.id;
      _selectedId = null;
      _gitStatus = null;
    });
    if (draft.kind != null) {
      unawaited(
        _wakeCapabilities(
          hostKey: draft.hostKey,
          serverId: draft.serverId,
          kind: draft.kind!,
          cwd: draft.cwd,
        ),
      );
    }
  }

  void _updateDraft(MaidAgentDraft updated) {
    final index = _drafts.indexWhere((d) => d.id == updated.id);
    if (index < 0) return;
    final previousKind = _drafts[index].kind;
    setState(() => _drafts[index] = updated);
    if (updated.kind != null && updated.kind != previousKind) {
      unawaited(
        _wakeCapabilities(
          hostKey: updated.hostKey,
          serverId: updated.serverId,
          kind: updated.kind!,
          cwd: updated.cwd,
        ),
      );
    }
  }

  void _discardDraft(String draftId) {
    setState(() {
      _drafts.removeWhere((d) => d.id == draftId);
      if (_selectedDraftId == draftId) _selectedDraftId = null;
    });
  }

  Future<void> _submitDraft(MaidAgentDraft draft, String firstPrompt) async {
    if (_launchingDraft || !draft.isReadyToSend) return;
    final kind = draft.kind!;
    final titleRaw = firstPrompt.replaceAll(RegExp(r'\s+'), ' ').trim();
    final title = titleRaw.length > 48
        ? '${titleRaw.substring(0, 47)}…'
        : titleRaw;

    setState(() => _launchingDraft = true);
    try {
      final created = await _service.start(
        serverId: draft.serverId,
        kind: kind,
        cwd: draft.cwd,
        title: title,
        worktreeBranch: draft.worktreeBranch,
        backend: draft.backend,
        permissionMode: draft.permissionMode,
        model: draft.model,
        reasoningEffort: draft.reasoningEffort,
        createDirectoryIfMissing: draft.isScratchpad,
      );
      if (!mounted) return;
      setState(() {
        _drafts.removeWhere((d) => d.id == draft.id);
        if (_selectedDraftId == draft.id) _selectedDraftId = null;
        _launchingDraft = false;
      });
      if (created != null) {
        setState(() {
          if (!_sessions.any((s) => s.id == created.id)) {
            _sessions = [created, ..._sessions];
          }
        });
        _select(created);
        unawaited(_send(firstPrompt));
        return;
      }
      // tmux backend: scan and attach to the new managed tmux session.
      await _scan();
      if (!mounted) return;
      final match = _sessions
          .where(
            (session) =>
                session.kind == kind &&
                session.managed &&
                session.hostKey == draft.hostKey &&
                (session.cwd == draft.cwd || session.cwd == null),
          )
          .firstOrNull;
      if (match != null) {
        _select(match);
        unawaited(
          Future<void>.delayed(const Duration(milliseconds: 900), () {
            if (mounted && _selectedId == match.id) {
              unawaited(_send(firstPrompt));
            }
          }),
        );
      }
    } catch (error) {
      if (mounted) {
        setState(() => _launchingDraft = false);
        _showError(error);
      }
    }
  }

  Future<void> _showAddWorkspaceDialog() async {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final server = _serverForHostKey(_selectedHostKey, servers);
    final pickedPath = await showMaidAgentFolderPickerDialog(
      context,
      server: server,
    );
    if (pickedPath == null || pickedPath.isEmpty || !mounted) return;
    final next = await _workspaceStore.add(
      hostKey: _selectedHostKey,
      path: pickedPath,
    );
    if (!mounted) return;
    setState(() => _workspaces = next);
  }

  Future<void> _removeWorkspace(MaidAgentWorkspace workspace) async {
    final next = await _workspaceStore.remove(workspace.id);
    if (!mounted) return;
    setState(() => _workspaces = next);
  }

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
      _selectedDraftId = null;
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
    unawaited(
      _wakeCapabilities(
        hostKey: session.hostKey,
        serverId: session.serverId,
        kind: session.kind,
        cwd: session.cwd,
      ),
    );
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

  bool _sessionBelongsToWorkspace(
    MaidAgentSession session,
    MaidAgentWorkspace workspace,
  ) {
    final cwd = session.cwd;
    if (cwd == null || cwd.isEmpty) return false;
    final cleanCwd = cwd.endsWith('/') && cwd.length > 1
        ? cwd.substring(0, cwd.length - 1)
        : cwd;
    return cleanCwd == workspace.path ||
        cleanCwd.startsWith('${workspace.path}/') ||
        cleanCwd.startsWith('${workspace.path}-wt-');
  }

  @override
  Widget build(BuildContext context) {
    ref.watch(maidAgentStatusWatcherProvider);
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];
    final sshSessions =
        ref.watch(sessionsProvider).asData?.value ?? const <SshSessionInfo>[];
    ref.watch(maidAgentServiceProvider);
    _syncSignature(servers, sshSessions);

    final validHostKeys = <String>{
      'local',
      for (final s in servers)
        if (s.connectionType != ServerConnectionType.serial.name)
          'server-${s.id}',
    };
    if (!validHostKeys.contains(_selectedHostKey)) {
      _selectedHostKey = 'local';
    }

    final hostWorkspaces = [
      for (final ws in _workspaces)
        if (ws.hostKey == _selectedHostKey) ws,
    ];
    final selectedDraft = _selectedDraft;
    final selected = _selected;

    return LayoutBuilder(
      builder: (context, constraints) {
        final narrow = constraints.maxWidth < 720;
        final sidebar = _buildSidebar(
          context,
          servers: servers,
          sshSessions: sshSessions,
          hostWorkspaces: hostWorkspaces,
          narrow: narrow,
        );
        final Widget detail;
        if (selectedDraft != null) {
          final draftKind = selectedDraft.kind;
          final draftCaps = draftKind == null
              ? null
              : _capabilitiesFor(selectedDraft.hostKey, draftKind);
          final draftProbing =
              draftKind != null &&
              _probingCapabilities.contains(
                _capKey(selectedDraft.hostKey, draftKind),
              );
          detail = MaidAgentDraftView(
            draft: selectedDraft,
            hostWorkspaces: hostWorkspaces,
            narrow: narrow,
            launching: _launchingDraft,
            capabilities: draftCaps,
            probingCapabilities: draftProbing,
            onRefreshCapabilities: () {
              if (draftKind != null) {
                unawaited(
                  _wakeCapabilities(
                    hostKey: selectedDraft.hostKey,
                    serverId: selectedDraft.serverId,
                    kind: draftKind,
                    cwd: selectedDraft.cwd,
                    forceRefresh: true,
                  ),
                );
              }
            },
            onBack: () => setState(() => _selectedDraftId = null),
            onDiscard: () => _discardDraft(selectedDraft.id),
            onChanged: _updateDraft,
            onAddWorkspace: () => unawaited(_showAddWorkspaceDialog()),
            onSubmit: (prompt) =>
                unawaited(_submitDraft(selectedDraft, prompt)),
          );
        } else if (selected != null) {
          detail = _buildDetail(context, selected, servers, narrow: narrow);
        } else {
          detail = _buildEmptyDetail(context);
        }
        if (narrow) {
          return (selected == null && selectedDraft == null)
              ? sidebar
              : Column(children: [Expanded(child: detail)]);
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            SizedBox(width: 280, child: sidebar),
            Expanded(child: detail),
          ],
        );
      },
    );
  }

  Widget _buildSidebar(
    BuildContext context, {
    required List<Server> servers,
    required List<SshSessionInfo> sshSessions,
    required List<MaidAgentWorkspace> hostWorkspaces,
    required bool narrow,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final query = _query.trim().toLowerCase();

    final connectedServerIds = {
      for (final s in sshSessions)
        if (s.status == SessionStatus.connected) s.serverId,
    };

    // Scope everything in the sidebar to the currently selected host!
    final hostSessions = [
      for (final s in _sessions)
        if (s.hostKey == _selectedHostKey) s,
    ];
    final hostDrafts = [
      for (final d in _drafts)
        if (d.hostKey == _selectedHostKey) d,
    ];

    final attentionCount = hostSessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    final activeCount = hostSessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;

    final filtered = [
      for (final session in hostSessions)
        if (_matchesFilter(session) &&
            (query.isEmpty ||
                session.title.toLowerCase().contains(query) ||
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

    // Assign sessions and drafts to tracked workspaces, leaving unmatched ones
    // in the Scratchpad / Other bucket.
    final sessionsByWorkspace = <String, List<MaidAgentSession>>{
      for (final ws in hostWorkspaces) ws.id: [],
    };
    final otherSessions = <MaidAgentSession>[];
    for (final session in unpinned) {
      MaidAgentWorkspace? matched;
      for (final ws in hostWorkspaces) {
        if (_sessionBelongsToWorkspace(session, ws)) {
          matched = ws;
          break;
        }
      }
      if (matched != null) {
        sessionsByWorkspace[matched.id]!.add(session);
      } else {
        otherSessions.add(session);
      }
    }

    final draftsByWorkspace = <String, List<MaidAgentDraft>>{
      for (final ws in hostWorkspaces) ws.id: [],
    };
    final scratchpadDrafts = <MaidAgentDraft>[];
    for (final draft in hostDrafts) {
      if (draft.workspaceId != null &&
          draftsByWorkspace.containsKey(draft.workspaceId)) {
        draftsByWorkspace[draft.workspaceId]!.add(draft);
      } else {
        scratchpadDrafts.add(draft);
      }
    }

    final selectedHostError =
        _hostErrors[_hostDisplayName(_selectedHostKey, servers)];
    final hasAnySidebarItems =
        hostWorkspaces.isNotEmpty ||
        hostDrafts.isNotEmpty ||
        filtered.isNotEmpty;

    return ColoredBox(
      color: scheme.surfaceContainerLow,
      child: Padding(
        padding: const EdgeInsets.all(MaidKitSpace.sm),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: DropdownButtonFormField<String>(
                    initialValue: _selectedHostKey,
                    isExpanded: true,
                    isDense: true,
                    decoration: const InputDecoration(
                      isDense: true,
                      contentPadding: EdgeInsets.symmetric(
                        horizontal: MaidKitSpace.sm,
                        vertical: 8,
                      ),
                    ),
                    items: [
                      DropdownMenuItem(
                        value: 'local',
                        child: Row(
                          children: [
                            Icon(
                              Symbols.computer,
                              size: 15,
                              color: scheme.primary,
                            ),
                            const SizedBox(width: MaidKitSpace.xs),
                            Expanded(
                              child: Text(
                                'agentHostThisDevice'.tr(),
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: theme.textTheme.labelLarge,
                              ),
                            ),
                          ],
                        ),
                      ),
                      for (final server in servers)
                        if (server.connectionType !=
                            ServerConnectionType.serial.name)
                          DropdownMenuItem(
                            value: 'server-${server.id}',
                            child: Row(
                              children: [
                                Container(
                                  width: 7,
                                  height: 7,
                                  decoration: BoxDecoration(
                                    shape: BoxShape.circle,
                                    color:
                                        connectedServerIds.contains(
                                              server.id,
                                            ) ||
                                            server.hasMaidCafeTerminalRoute
                                        ? const Color(0xFF81C784)
                                        : scheme.outlineVariant,
                                  ),
                                ),
                                const SizedBox(width: MaidKitSpace.xs),
                                Expanded(
                                  child: Text(
                                    server.name,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: theme.textTheme.labelLarge,
                                  ),
                                ),
                              ],
                            ),
                          ),
                    ],
                    onChanged: (value) {
                      if (value != null) _selectHost(value);
                    },
                  ),
                ),
                const SizedBox(width: MaidKitSpace.xxs),
                IconButton(
                  tooltip: 'agentHostAddFolder'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => unawaited(_showAddWorkspaceDialog()),
                  icon: const Icon(Symbols.create_new_folder, size: 18),
                ),
                IconButton(
                  tooltip: 'agentHostRefresh'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: _scanning ? null : () => unawaited(_scan()),
                  icon: _scanning
                      ? const SizedBox(
                          width: 15,
                          height: 15,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Symbols.refresh, size: 18),
                ),
                IconButton.filledTonal(
                  tooltip: 'agentHostNewScratchpad'.tr(),
                  visualDensity: VisualDensity.compact,
                  onPressed: () => _createDraft(),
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
                    count: hostSessions.length,
                    selected: _filter == _SessionFilter.all,
                    onTap: () => setState(() => _filter = _SessionFilter.all),
                  ),
                  _FilterChip(
                    label: 'agentHostFilterActive'.tr(),
                    count: activeCount,
                    selected: _filter == _SessionFilter.active,
                    onTap: () =>
                        setState(() => _filter = _SessionFilter.active),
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
                    onTap: () =>
                        setState(() => _filter = _SessionFilter.exited),
                  ),
                ],
              ),
            ),
            if (_scanError != null)
              Padding(
                padding: const EdgeInsets.only(top: MaidKitSpace.xs),
                child: Text(
                  _scanError!,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.error,
                  ),
                ),
              ),
            if (selectedHostError != null)
              Padding(
                padding: const EdgeInsets.only(top: MaidKitSpace.xs),
                child: Text(
                  selectedHostError,
                  maxLines: 3,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ),
            const SizedBox(height: MaidKitSpace.sm),
            Expanded(
              child: !hasAnySidebarItems
                  ? MaidKitEmptyState(
                      compact: true,
                      icon: Symbols.hub,
                      title: 'agentHostEmpty'.tr(),
                      description: 'agentHostEmptyWorkspaceHint'.tr(),
                      action: Wrap(
                        spacing: MaidKitSpace.xs,
                        runSpacing: MaidKitSpace.xs,
                        alignment: WrapAlignment.center,
                        children: [
                          FilledButton.tonalIcon(
                            onPressed: () => _createDraft(),
                            icon: const Icon(Symbols.add, size: 16),
                            label: Text('agentHostNew'.tr()),
                          ),
                          OutlinedButton.icon(
                            onPressed: () =>
                                unawaited(_showAddWorkspaceDialog()),
                            icon: const Icon(
                              Symbols.create_new_folder,
                              size: 16,
                            ),
                            label: Text('agentHostAddFolder'.tr()),
                          ),
                        ],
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
                        for (final ws in hostWorkspaces) ...[
                          _SidebarSectionHeader(
                            icon: Symbols.folder,
                            label: ws.name,
                            tooltip: ws.path,
                            count:
                                draftsByWorkspace[ws.id]!.length +
                                sessionsByWorkspace[ws.id]!.length,
                            collapsed: _collapsedSections.contains(ws.id),
                            onToggleCollapse: () => setState(() {
                              if (!_collapsedSections.add(ws.id)) {
                                _collapsedSections.remove(ws.id);
                              }
                            }),
                            onAdd: () => _createDraft(workspace: ws),
                            onRemove: () => unawaited(_removeWorkspace(ws)),
                          ),
                          if (!_collapsedSections.contains(ws.id)) ...[
                            for (final draft in draftsByWorkspace[ws.id]!)
                              _DraftTile(
                                draft: draft,
                                selected: draft.id == _selectedDraftId,
                                onTap: () => _selectDraft(draft),
                                onDiscard: () => _discardDraft(draft.id),
                              ),
                            for (final session in sessionsByWorkspace[ws.id]!)
                              _SessionTile(
                                session: session,
                                selected: session.id == _selectedId,
                                pinned: false,
                                onTap: () => _select(session),
                                onTogglePin: () => _togglePin(session),
                              ),
                          ],
                        ],
                        if (scratchpadDrafts.isNotEmpty ||
                            otherSessions.isNotEmpty) ...[
                          _SidebarSectionHeader(
                            icon: Symbols.bolt,
                            label: 'agentHostScratchpadSection'.tr(),
                            count:
                                scratchpadDrafts.length + otherSessions.length,
                            collapsed: _collapsedSections.contains(
                              '_scratchpad',
                            ),
                            onToggleCollapse: () => setState(() {
                              if (!_collapsedSections.add('_scratchpad')) {
                                _collapsedSections.remove('_scratchpad');
                              }
                            }),
                            onAdd: () => _createDraft(),
                          ),
                          if (!_collapsedSections.contains('_scratchpad')) ...[
                            for (final draft in scratchpadDrafts)
                              _DraftTile(
                                draft: draft,
                                selected: draft.id == _selectedDraftId,
                                onTap: () => _selectDraft(draft),
                                onDiscard: () => _discardDraft(draft.id),
                              ),
                            for (final session in otherSessions)
                              _SessionTile(
                                session: session,
                                selected: session.id == _selectedId,
                                pinned: false,
                                onTap: () => _select(session),
                                onTogglePin: () => _togglePin(session),
                              ),
                          ],
                        ],
                      ],
                    ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildEmptyDetail(BuildContext context) {
    final hostSessions = [
      for (final s in _sessions)
        if (s.hostKey == _selectedHostKey) s,
    ];
    final running = hostSessions
        .where((s) => s.status == MaidAgentStatus.running)
        .length;
    final attention = hostSessions
        .where(
          (s) =>
              s.status == MaidAgentStatus.waiting ||
              s.status == MaidAgentStatus.idle,
        )
        .length;
    return Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 440),
        child: MaidKitEmptyState(
          icon: Symbols.hub,
          title: hostSessions.isEmpty
              ? 'agentHostEmpty'.tr()
              : 'agentHostOverviewTitle'.tr(),
          description: hostSessions.isEmpty
              ? 'agentHostEmptyWorkspaceHint'.tr()
              : 'agentHostOverviewSummary'.tr(
                  namedArgs: {
                    'total': '${hostSessions.length}',
                    'running': '$running',
                    'attention': '$attention',
                  },
                ),
          action: Wrap(
            spacing: MaidKitSpace.sm,
            runSpacing: MaidKitSpace.xs,
            alignment: WrapAlignment.center,
            children: [
              FilledButton.tonalIcon(
                onPressed: () => _createDraft(),
                icon: const Icon(Symbols.add, size: 16),
                label: Text('agentHostNew'.tr()),
              ),
              OutlinedButton.icon(
                onPressed: () => unawaited(_showAddWorkspaceDialog()),
                icon: const Icon(Symbols.create_new_folder, size: 16),
                label: Text('agentHostAddFolder'.tr()),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _showSessionDetailsSheet(MaidAgentSession session) async {
    final definition = maidAgentDefinition(session.kind);
    await showModalBottomSheet<void>(
      context: context,
      builder: (sheetContext) {
        final theme = Theme.of(sheetContext);
        final scheme = theme.colorScheme;
        Widget row(String label, String value, {VoidCallback? onCopy}) =>
            Padding(
              padding: const EdgeInsets.symmetric(vertical: MaidKitSpace.xs),
              child: Row(
                children: [
                  SizedBox(
                    width: 110,
                    child: Text(
                      label,
                      style: theme.textTheme.labelMedium?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                  Expanded(
                    child: SelectableText(
                      value,
                      style: theme.textTheme.bodySmall?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                      ),
                    ),
                  ),
                  if (onCopy != null)
                    IconButton(
                      tooltip: 'agentHostCopyPath'.tr(),
                      visualDensity: VisualDensity.compact,
                      onPressed: onCopy,
                      icon: const Icon(Symbols.content_copy, size: 15),
                    ),
                ],
              ),
            );
        return SafeArea(
          child: Padding(
            padding: const EdgeInsets.all(MaidKitSpace.lg),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  session.title,
                  style: theme.textTheme.titleMedium?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: MaidKitSpace.md),
                row('agentHostSelectAgent'.tr(), definition.name),
                row('Host', session.hostName),
                row(
                  'Runtime',
                  session.isStructured ? 'Structured (JSON)' : 'tmux',
                ),
                if (session.model?.isNotEmpty == true)
                  row('agentHostSelectModel'.tr(), session.model!),
                if (session.reasoningEffort?.isNotEmpty == true)
                  row(
                    'agentHostReasoningEffort'.tr(),
                    session.reasoningEffort!,
                  ),
                if (_gitStatus?.isGitRepo == true && _gitStatus?.branch != null)
                  row(
                    'Git',
                    _gitStatus!.isWorktree
                        ? '${_gitStatus!.branch!} (worktree)'
                        : _gitStatus!.branch!,
                  ),
                if (session.cwd?.isNotEmpty == true)
                  row(
                    'agentHostWorkspaceFolder'.tr(),
                    session.cwd!,
                    onCopy: () {
                      Clipboard.setData(ClipboardData(text: session.cwd!));
                      Navigator.of(sheetContext).pop();
                    },
                  ),
              ],
            ),
          ),
        );
      },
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

    return Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.md,
        MaidKitSpace.sm,
        MaidKitSpace.md,
        0,
      ),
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
                  icon: const Icon(Symbols.arrow_back, size: 18),
                ),
              Icon(_agentIcon(session.kind), size: 18, color: scheme.primary),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: Text(
                  session.title,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.titleSmall?.copyWith(
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              const SizedBox(width: MaidKitSpace.sm),
              _PaneTabButton(
                icon: Symbols.terminal,
                label: 'agentHostTabSession'.tr(),
                selected: _activePane == _WorkspacePane.session,
                onTap: () =>
                    setState(() => _activePane = _WorkspacePane.session),
              ),
              const SizedBox(width: MaidKitSpace.xs),
              _PaneTabButton(
                icon: Symbols.difference,
                label: changesCount > 0
                    ? '${'agentHostTabChanges'.tr()} ($changesCount)'
                    : 'agentHostTabChanges'.tr(),
                selected: _activePane == _WorkspacePane.changes,
                onTap: () =>
                    setState(() => _activePane = _WorkspacePane.changes),
              ),
              const SizedBox(width: MaidKitSpace.xs),
              _PaneTabButton(
                icon: Symbols.folder,
                label: 'agentHostFiles'.tr(),
                selected: _activePane == _WorkspacePane.files,
                onTap: () => setState(() => _activePane = _WorkspacePane.files),
              ),
              if (interactive && session.status == MaidAgentStatus.running) ...[
                const SizedBox(width: MaidKitSpace.xs),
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
              ],
              PopupMenuButton<String>(
                tooltip: 'agentHostComposerMore'.tr(),
                icon: Icon(
                  Symbols.more_vert,
                  size: 18,
                  color: scheme.onSurfaceVariant,
                ),
                onSelected: (action) {
                  switch (action) {
                    case 'info':
                      unawaited(_showSessionDetailsSheet(session));
                    case 'copy':
                      Clipboard.setData(ClipboardData(text: terminalText));
                    case 'attach':
                      if (server != null && hasTmux) {
                        ref
                            .read(terminalTabsProvider.notifier)
                            .openTmuxSession(
                              server,
                              sessionName: session.tmuxSession!,
                            );
                      }
                    case 'refresh':
                      _select(session);
                    case 'delete':
                      unawaited(_deleteSession(session));
                  }
                },
                itemBuilder: (context) => [
                  PopupMenuItem<String>(
                    value: 'info',
                    child: Row(
                      children: [
                        const Icon(Symbols.info, size: 16),
                        const SizedBox(width: MaidKitSpace.sm),
                        Text(definition.name),
                      ],
                    ),
                  ),
                  if (_activePane == _WorkspacePane.session && hasTerminal)
                    PopupMenuItem<String>(
                      value: 'copy',
                      child: Row(
                        children: [
                          const Icon(Symbols.content_copy, size: 16),
                          const SizedBox(width: MaidKitSpace.sm),
                          Text('agentHostCopyOutput'.tr()),
                        ],
                      ),
                    ),
                  if (server != null && hasTmux)
                    PopupMenuItem<String>(
                      value: 'attach',
                      child: Row(
                        children: [
                          const Icon(Symbols.open_in_new, size: 16),
                          const SizedBox(width: MaidKitSpace.sm),
                          Text('agentHostAttachTerminal'.tr()),
                        ],
                      ),
                    ),
                  PopupMenuItem<String>(
                    value: 'refresh',
                    child: Row(
                      children: [
                        const Icon(Symbols.refresh, size: 16),
                        const SizedBox(width: MaidKitSpace.sm),
                        Text('agentHostRefresh'.tr()),
                      ],
                    ),
                  ),
                  if (session.managed) ...[
                    const PopupMenuDivider(),
                    PopupMenuItem<String>(
                      value: 'delete',
                      child: Row(
                        children: [
                          Icon(
                            Symbols.delete_outline,
                            size: 16,
                            color: scheme.error,
                          ),
                          const SizedBox(width: MaidKitSpace.sm),
                          Text(
                            'agentHostDelete'.tr(),
                            style: TextStyle(color: scheme.error),
                          ),
                        ],
                      ),
                    ),
                  ],
                ],
              ),
            ],
          ),
          const SizedBox(height: MaidKitSpace.xs),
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
            agentKind: session.kind,
            isStructured: session.isStructured,
            model: session.model,
            reasoningEffort: session.reasoningEffort,
            permissionMode: session.permissionMode,
            capabilities: _capabilitiesFor(session.hostKey, session.kind),
            probingCapabilities: _probingCapabilities.contains(
              _capKey(session.hostKey, session.kind),
            ),
            onRefreshCapabilities: () => unawaited(
              _wakeCapabilities(
                hostKey: session.hostKey,
                serverId: session.serverId,
                kind: session.kind,
                cwd: session.cwd,
                forceRefresh: true,
              ),
            ),
            onModelChanged: (model) {
              _service.updateStructuredSessionConfig(
                session.id,
                model: model,
                clearModel: model == null,
              );
            },
            onReasoningEffortChanged: (effort) {
              _service.updateStructuredSessionConfig(
                session.id,
                reasoningEffort: effort,
                clearReasoningEffort: effort == null,
              );
            },
            onPermissionModeChanged: (mode) {
              _service.updateStructuredSessionConfig(
                session.id,
                permissionMode: mode,
              );
            },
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
    this.icon,
    this.tooltip,
    this.collapsed = false,
    this.onToggleCollapse,
    this.onAdd,
    this.onRemove,
  });

  final IconData? icon;
  final String label;
  final String? tooltip;
  final int count;
  final bool collapsed;
  final VoidCallback? onToggleCollapse;
  final VoidCallback? onAdd;
  final VoidCallback? onRemove;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final titleRow = Row(
      children: [
        if (onToggleCollapse != null)
          Icon(
            collapsed ? Symbols.chevron_right : Symbols.expand_more,
            size: 14,
            color: scheme.onSurfaceVariant,
          ),
        if (icon != null) ...[
          Icon(icon, size: 13, color: scheme.onSurfaceVariant),
          const SizedBox(width: 4),
        ],
        Flexible(
          child: Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.labelSmall?.copyWith(
              fontWeight: FontWeight.w700,
              letterSpacing: 0.4,
              color: scheme.onSurfaceVariant,
            ),
          ),
        ),
        if (count > 0) ...[
          const SizedBox(width: 4),
          Text(
            '$count',
            style: theme.textTheme.labelSmall?.copyWith(
              fontFamily: MaidKitFonts.mono,
              color: scheme.onSurfaceVariant.withValues(alpha: 0.7),
            ),
          ),
        ],
      ],
    );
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
                child: tooltip != null
                    ? Tooltip(message: tooltip!, child: titleRow)
                    : titleRow,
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
          if (onRemove != null)
            IconButton(
              tooltip: 'agentHostRemoveFolder'.tr(),
              visualDensity: VisualDensity.compact,
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints.tightFor(width: 22, height: 22),
              onPressed: onRemove,
              icon: Icon(
                Symbols.close,
                size: 13,
                color: scheme.onSurfaceVariant.withValues(alpha: 0.7),
              ),
            ),
        ],
      ),
    );
  }
}

class _DraftTile extends StatelessWidget {
  const _DraftTile({
    required this.draft,
    required this.selected,
    required this.onTap,
    required this.onDiscard,
  });

  final MaidAgentDraft draft;
  final bool selected;
  final VoidCallback onTap;
  final VoidCallback onDiscard;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final subtitle = draft.kind == null
        ? 'agentHostDraftUnselected'.tr()
        : [
            maidAgentDisplayName(draft.kind!),
            if (draft.model != null) draft.model!,
          ].join(' · ');
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: Material(
        color: selected ? scheme.surfaceContainerHighest : Colors.transparent,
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
                Icon(
                  draft.kind == null
                      ? Symbols.edit_square
                      : _agentIcon(draft.kind!),
                  size: 17,
                  color: selected ? scheme.primary : scheme.onSurfaceVariant,
                ),
                const SizedBox(width: MaidKitSpace.sm),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'agentHostNewConversation'.tr(),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium?.copyWith(
                          fontStyle: FontStyle.italic,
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
                IconButton(
                  tooltip: 'agentHostDiscardDraft'.tr(),
                  visualDensity: VisualDensity.compact,
                  padding: EdgeInsets.zero,
                  constraints: const BoxConstraints.tightFor(
                    width: 24,
                    height: 24,
                  ),
                  onPressed: onDiscard,
                  icon: Icon(
                    Symbols.close,
                    size: 14,
                    color: scheme.onSurfaceVariant,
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

class _PaneTabButton extends StatelessWidget {
  const _PaneTabButton({
    required this.icon,
    required this.label,
    required this.selected,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return InkWell(
      borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: selected ? scheme.surfaceContainerHigh : Colors.transparent,
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              icon,
              size: 14,
              color: selected ? scheme.onSurface : scheme.onSurfaceVariant,
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: theme.textTheme.labelMedium?.copyWith(
                color: selected ? scheme.onSurface : scheme.onSurfaceVariant,
                fontWeight: selected ? FontWeight.w600 : null,
              ),
            ),
          ],
        ),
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
        color: selected ? scheme.surfaceContainerHighest : Colors.transparent,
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
