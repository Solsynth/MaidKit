import 'dart:async';
import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_session_adapter.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/servers/server_connection_actions.dart';
import 'package:maid_kit/shared/presentation/ansi_log_view.dart';
import 'package:maid_kit/shared/presentation/app_scaffold.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_completion.dart';
import 'maidagent_agents.dart';
import 'maidagent_composer.dart';
import 'maidagent_controller.dart';
import 'maidagent_draft_view.dart';
import 'maidagent_files_panel.dart';
import 'maidagent_folder_picker.dart';
import 'maidagent_hud.dart';
import 'maidagent_models.dart';
import 'maidagent_providers.dart';
import 'maidagent_service.dart';
import 'maidagent_terminal.dart';
import 'maidagent_timeline.dart';
import 'maidagent_ui.dart';
import 'maidagent_workspaces.dart';

/// The body of one MaidAgent conversation workspace tab.
///
/// A draft tab shows the composer-first draft setup until its first message
/// launches a session; after that the same tab (retargeted in place) shows the
/// live session timeline, changes, files and composer.
class MaidAgentConversationPage extends ConsumerStatefulWidget {
  const MaidAgentConversationPage({
    super.key,
    required this.tab,
    this.autofocus = false,
  });

  final MaidAgentConversationTab tab;
  final bool autofocus;

  @override
  ConsumerState<MaidAgentConversationPage> createState() =>
      _MaidAgentConversationPageState();
}

class _MaidAgentConversationPageState
    extends ConsumerState<MaidAgentConversationPage> {
  final _input = TextEditingController();
  final _inputFocus = FocusNode(debugLabel: 'MaidAgent conversation input');

  late final MaidAgentService _agentService;
  late final MaidAgentWorkspaceController _workspaceController;
  StreamSubscription<String>? _structuredSub;

  var _countedVisible = false;
  var _visible = false;

  String? _boundSessionId;
  MaidAgentSession? _session;
  String? _detailError;
  bool _detailLoading = false;
  List<MaidAgentEvent> _events = const [];
  String _terminalRaw = '';
  MaidAgentTerminalParse? _terminalParsed;
  int _cursor = 0;
  int _detailGeneration = 0;
  Timer? _terminalTimer;
  StreamSubscription<MaidAgentEventPage>? _daemonSub;
  Completer<void>? _daemonDone;
  bool _capturing = false;

  MaidAgentGitStatus? _gitStatus;
  MaidAgentHud? _daemonHud;

  List<MaidAgentFileEntry> _suggestions = const [];
  int _suggestionIndex = 0;
  Timer? _completeDebounce;
  int _completeGeneration = 0;
  bool _sending = false;
  final List<(String, String)> _uploaded = [];
  final List<String> _sentHistory = [];
  final List<MaidAgentQueuedPrompt> _queue = [];
  int _queueSeq = 0;
  bool _launchingDraft = false;

  @override
  void initState() {
    super.initState();
    _agentService = ref.read(maidAgentServiceProvider);
    _workspaceController = ref.read(maidAgentWorkspaceProvider.notifier);
    _structuredSub = _agentService.structuredChanges.listen(
      _onStructuredChange,
    );
    if (widget.autofocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _inputFocus.requestFocus();
      });
    }
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final visible = TerminalViewportVisibility.of(context);
    if (visible == _visible) return;
    _visible = visible;
    if (visible == _countedVisible) return;
    _countedVisible = visible;
    if (visible) {
      _workspaceController.viewBecameVisible();
      if (_boundSessionId != null && _session != null) {
        final session = _session!;
        if (!session.isStructured &&
            session.source != MaidAgentSource.daemon &&
            _terminalTimer != null) {
          unawaited(_captureTerminal(session, _detailGeneration));
        }
      }
    } else {
      _workspaceController.viewBecameHidden();
    }
  }

  @override
  void dispose() {
    _structuredSub?.cancel();
    _completeDebounce?.cancel();
    _stopDetail();
    if (_countedVisible) {
      _workspaceController.viewBecameHidden();
      _countedVisible = false;
    }
    if (widget.tab.isDraft) {
      _workspaceController.discardDraft(widget.tab.conversationId);
    }
    _input.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  void _stopDetail() {
    _detailGeneration++;
    _terminalTimer?.cancel();
    _terminalTimer = null;
    unawaited(_daemonSub?.cancel());
    _daemonSub = null;
    final done = _daemonDone;
    _daemonDone = null;
    if (done != null && !done.isCompleted) done.complete();
  }

  void _openGitReview(MaidAgentSession session) {
    ref
        .read(terminalTabsProvider.notifier)
        .openMaidAgentGitReview(
          sessionId: session.id,
          title: session.title.isEmpty
              ? 'agentHostNewConversation'.tr()
              : session.title,
        );
  }

  void _closeThisTab() {
    final state = ref.read(terminalTabsProvider);
    final owner = state.tabForContent(widget.tab.id);
    if (owner == null) return;
    final paneId = owner.paneIdForContent(widget.tab.id);
    if (paneId == null) return;
    unawaited(
      ref.read(terminalTabsProvider.notifier).closePaneInTab(owner.id, paneId),
    );
  }

  void _onStructuredChange(String sessionId) {
    if (!mounted || sessionId != _boundSessionId) return;
    final updated = _agentService.structuredRuntime.sessionById(sessionId);
    if (updated == null) return;
    final previousStatus = _session?.status;
    _session = updated;
    setState(() {
      _events = _agentService.structuredTimeline(updated);
      _detailLoading = false;
      _detailError = null;
    });
    _syncTabMeta(updated);
    if (previousStatus == MaidAgentStatus.running &&
        updated.status == MaidAgentStatus.idle &&
        _queue.isNotEmpty) {
      final next = _queue.removeAt(0);
      unawaited(_send(next.text));
    }
  }

  void _syncTabMeta(MaidAgentSession session) {
    final title = session.title.isEmpty
        ? 'agentHostNewConversation'.tr()
        : session.title;
    final working = session.status == MaidAgentStatus.running;
    if (widget.tab.title == title && widget.tab.working == working) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      ref
          .read(terminalTabsProvider.notifier)
          .updateMaidAgentConversationTab(
            widget.tab.id,
            title: title,
            working: working,
          );
    });
  }

  void _bindSession(MaidAgentSession session) {
    _stopDetail();
    _completeDebounce?.cancel();
    _completeGeneration++;
    _boundSessionId = session.id;
    _session = session;
    setState(() {
      _detailError = null;
      _detailLoading = true;
      _events = const [];
      _terminalRaw = '';
      _terminalParsed = null;
      _gitStatus = null;
      _daemonHud = null;
      _cursor = 0;
      _suggestions = const [];
      _suggestionIndex = 0;
      _uploaded.clear();
      _sending = false;
      _queue.clear();
      _sentHistory.clear();
    });
    final generation = _detailGeneration;
    unawaited(_loadGitStatus(session, generation));
    unawaited(
      _workspaceController.wakeCapabilities(
        hostKey: session.hostKey,
        serverId: session.serverId,
        kind: session.kind,
        cwd: session.cwd,
      ),
    );
    if (session.isStructured) {
      final initial = _agentService.structuredTimeline(session);
      if (initial.isNotEmpty) {
        setState(() {
          _events = initial;
          _detailLoading = false;
        });
      }
      unawaited(_loadStructuredTranscript(session, generation));
    } else if (session.source == MaidAgentSource.daemon) {
      unawaited(_streamDaemon(session, generation));
    } else {
      _terminalTimer = Timer.periodic(const Duration(milliseconds: 450), (_) {
        if (_visible) unawaited(_captureTerminal(session, generation));
      });
      unawaited(_captureTerminal(session, generation));
    }
    _syncTabMeta(session);
  }

  Future<void> _loadStructuredTranscript(
    MaidAgentSession session,
    int generation,
  ) async {
    try {
      final events = await _agentService.loadStructuredTranscript(session);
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
      final status = await _agentService.gitStatus(session);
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
      final raw = await _agentService.captureTerminal(session);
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

  Future<void> _streamDaemon(MaidAgentSession session, int generation) async {
    while (mounted && generation == _detailGeneration) {
      final done = Completer<void>();
      _daemonDone = done;
      try {
        final stream = _agentService.daemonEventsStream(
          session,
          since: _cursor,
        );
        if (!mounted || generation != _detailGeneration) {
          if (!done.isCompleted) done.complete();
          return;
        }
        _daemonSub = stream.listen(
          (page) {
            if (!mounted || generation != _detailGeneration) return;
            _applyDaemonPage(page);
          },
          onError: (Object error, StackTrace stackTrace) {
            if (!mounted || generation != _detailGeneration) return;
            setState(() {
              _detailLoading = false;
              _detailError = '$error';
            });
          },
          onDone: () {
            if (!done.isCompleted) done.complete();
          },
        );
        await done.future;
      } catch (error) {
        if (!mounted || generation != _detailGeneration) return;
        setState(() {
          _detailLoading = false;
          _detailError = '$error';
        });
        if (!done.isCompleted) done.complete();
      } finally {
        if (identical(_daemonDone, done)) _daemonDone = null;
        _daemonSub = null;
      }
      if (!mounted || generation != _detailGeneration) return;
      await Future<void>.delayed(const Duration(seconds: 2));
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
        final index = events.indexWhere((existing) => existing.id == event.id);
        if (index >= 0) {
          events[index] = event;
        } else {
          events.add(event);
        }
      }
    }
    if (events.length > 200) {
      events.removeRange(0, events.length - 200);
    }
    setState(() {
      _terminalRaw = terminalRaw;
      _terminalParsed = terminalParsed;
      _events = events;
      _daemonHud = page.hud ?? _daemonHud;
      _cursor = page.cursor;
      _detailLoading = false;
      _detailError = null;
    });
  }

  MaidAgentSession? get _currentSession {
    if (widget.tab.isDraft) return null;
    return ref
        .read(maidAgentWorkspaceProvider)
        .sessionById(widget.tab.conversationId);
  }

  Future<void> _send([String? overrideText]) async {
    final session = _currentSession ?? _session;
    if (session == null || _sending) return;
    final text = overrideText ?? _input.text;
    if (text.trim().isEmpty) return;
    setState(() => _sending = true);
    try {
      await _sendToSession(session, text);
      if (!mounted) return;
      if (overrideText == null) {
        _input.clear();
      }
      _dismissSuggestions();
    } catch (error) {
      _showError(error);
    } finally {
      if (mounted) setState(() => _sending = false);
    }
  }

  Future<void> _sendToSession(MaidAgentSession session, String text) async {
    if (session.status == MaidAgentStatus.running &&
        _agentService.supportsSteering(session)) {
      await _workspaceController.steer(session, text);
    } else {
      await _workspaceController.sendInput(session, text);
    }
    _rememberSent(text);
    if (mounted &&
        session.source != MaidAgentSource.daemon &&
        session.id == _boundSessionId) {
      unawaited(_captureTerminal(session, _detailGeneration));
    }
  }

  void _rememberSent(String text) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) return;
    if (_sentHistory.isEmpty || _sentHistory.first != trimmed) {
      _sentHistory.insert(0, trimmed);
      if (_sentHistory.length > 50) _sentHistory.removeLast();
    }
  }

  Future<void> _steer(MaidAgentSession session, String text) async {
    final trimmed = text.trim();
    if (trimmed.isEmpty) return;
    try {
      await _workspaceController.steer(session, trimmed);
      _rememberSent(trimmed);
    } catch (error) {
      _showError(error);
    }
  }

  void _enqueuePrompt(MaidAgentSession session, String text) {
    final trimmed = text.trim();
    if (trimmed.isEmpty) return;
    setState(() {
      _queue.add(MaidAgentQueuedPrompt(id: 'q-${++_queueSeq}', text: trimmed));
      _input.clear();
    });
  }

  void _sendQueuedNow(MaidAgentSession session, String id) {
    final index = _queue.indexWhere((item) => item.id == id);
    if (index < 0) return;
    final item = _queue.removeAt(index);
    setState(() {});
    unawaited(_send(item.text));
  }

  void _editQueued(MaidAgentSession session, String id) {
    final index = _queue.indexWhere((item) => item.id == id);
    if (index < 0) return;
    final item = _queue.removeAt(index);
    setState(() {
      _input.value = TextEditingValue(
        text: item.text,
        selection: TextSelection.collapsed(offset: item.text.length),
      );
    });
    _inputFocus.requestFocus();
  }

  void _cancelQueued(MaidAgentSession session, String id) {
    setState(() => _queue.removeWhere((item) => item.id == id));
  }

  Future<void> _sendKey(String key) async {
    final session = _currentSession ?? _session;
    if (session == null) return;
    try {
      await _workspaceController.sendKeys(session, [key]);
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
      final path = await _agentService.upload(session, name, bytes);
      if (!mounted) return;
      setState(() {
        _uploaded.add((name, path));
        _insertText(path);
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
    _completeGeneration++;
    final session = _currentSession ?? _session;
    if (session == null) return;

    final completion = maidAgentCompletionQuery(
      text,
      selection: _input.selection,
    );
    if (completion == null) {
      _dismissSuggestions();
      return;
    }
    // `@` alone lists the working directory's top level; `@foo` narrows it.
    final query = completion.query;
    final generation = _completeGeneration;
    final sessionId = session.id;
    final tabConversationId = widget.tab.conversationId;
    _completeDebounce = Timer(const Duration(milliseconds: 160), () async {
      try {
        final entries = await _agentService.complete(session, query);
        if (!mounted ||
            generation != _completeGeneration ||
            widget.tab.conversationId != tabConversationId ||
            _boundSessionId != sessionId) {
          return;
        }
        setState(() {
          _suggestions = entries;
          _suggestionIndex = 0;
        });
      } catch (_) {
        if (mounted &&
            generation == _completeGeneration &&
            widget.tab.conversationId == tabConversationId) {
          setState(() {
            _suggestions = const [];
            _suggestionIndex = 0;
          });
        }
      }
    });
  }

  void _dismissSuggestions() {
    _completeDebounce?.cancel();
    _completeGeneration++;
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
      await _workspaceController.deleteSession(session);
      if (!mounted) return;
      _closeThisTab();
    } catch (error) {
      _showError(error);
    }
  }

  Future<void> _previewAttachment(MaidAgentSession session, String path) async {
    try {
      final preview = await _agentService.preview(session, path);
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

  Future<void> _showAddWorkspaceDialog(MaidAgentDraft draft) async {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final server = draft.serverId == null
        ? null
        : servers.where((s) => s.id == draft.serverId).firstOrNull;
    final pickedPath = await showMaidAgentFolderPickerDialog(
      context,
      server: server,
    );
    if (pickedPath == null || pickedPath.isEmpty || !mounted) return;
    await _workspaceController.addWorkspace(
      hostKey: draft.hostKey,
      path: pickedPath,
    );
  }

  Future<void> _submitDraft(MaidAgentDraft draft, String firstPrompt) async {
    if (_launchingDraft || !draft.isReadyToSend) return;
    final titleRaw = firstPrompt.replaceAll(RegExp(r'\s+'), ' ').trim();
    final title = titleRaw.length > 48
        ? '${titleRaw.substring(0, 47)}…'
        : (titleRaw.isEmpty ? 'agentHostNewConversation'.tr() : titleRaw);
    setState(() => _launchingDraft = true);
    try {
      final created = await _workspaceController.launchDraft(
        draft,
        title: title,
      );
      if (!mounted) return;
      setState(() => _launchingDraft = false);
      if (created == null) return;
      ref
          .read(terminalTabsProvider.notifier)
          .updateMaidAgentConversationTab(
            widget.tab.id,
            conversationId: created.id,
            title: title,
            isDraft: false,
            working: true,
          );
      _bindSession(created);
      if (!created.isStructured) {
        if (created.source == MaidAgentSource.daemon) {
          await Future<void>.delayed(const Duration(milliseconds: 900));
        } else {
          await _waitForTerminalOutput(created);
        }
        if (!mounted) return;
      }
      await _sendToSession(created, firstPrompt);
    } catch (error) {
      if (!mounted) return;
      setState(() => _launchingDraft = false);
      _showError(error);
    }
  }

  /// Waits for the launched TUI to paint its first frame before typing the
  /// opening prompt, so a slower terminal agent does not swallow the input.
  Future<void> _waitForTerminalOutput(MaidAgentSession session) async {
    final deadline = DateTime.now().add(const Duration(seconds: 4));
    while (mounted && DateTime.now().isBefore(deadline)) {
      await _captureTerminal(session, _detailGeneration);
      if (_terminalRaw.trim().isNotEmpty) {
        await Future<void>.delayed(const Duration(milliseconds: 450));
        return;
      }
      await Future<void>.delayed(const Duration(milliseconds: 150));
    }
    await Future<void>.delayed(const Duration(milliseconds: 600));
  }

  Future<List<MaidAgentFileEntry>> _completeForDraft(
    MaidAgentDraft draft,
    String prefix,
  ) => _agentService.completePath(
    source: draft.serverId == null
        ? MaidAgentSource.local
        : MaidAgentSource.ssh,
    cwd: draft.cwd,
    serverId: draft.serverId,
    prefix: prefix,
  );

  @override
  Widget build(BuildContext context) {
    ref.watch(maidAgentStatusWatcherProvider);
    final workspace = ref.watch(maidAgentWorkspaceProvider);
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];

    if (widget.tab.isDraft) {
      final draft = workspace.draftById(widget.tab.conversationId);
      if (draft == null) {
        return const Center(child: CircularProgressIndicator(strokeWidth: 2));
      }
      final kind = draft.kind;
      final caps = kind == null
          ? null
          : _workspaceController.capabilitiesFor(draft.hostKey, kind);
      final probing =
          kind != null &&
          (workspace.probingCapabilities(draft.hostKey, kind) ||
              _workspaceController.probingCapabilities(draft.hostKey, kind));
      final hostWorkspaces = [
        for (final ws in workspace.workspaces)
          if (ws.hostKey == draft.hostKey) ws,
      ];
      return MaidKitAppScaffold(
        body: MaidAgentDraftView(
          draft: draft,
          hostWorkspaces: hostWorkspaces,
          narrow: false,
          launching: _launchingDraft,
          capabilities: caps,
          probingCapabilities: probing,
          onRefreshCapabilities: () {
            if (kind != null) {
              unawaited(
                _workspaceController.wakeCapabilities(
                  hostKey: draft.hostKey,
                  serverId: draft.serverId,
                  kind: kind,
                  cwd: draft.cwd,
                  forceRefresh: true,
                ),
              );
            }
          },
          onBack: () {},
          onDiscard: () {
            _workspaceController.discardDraft(draft.id);
            _closeThisTab();
          },
          onChanged: _workspaceController.updateDraft,
          onAddWorkspace: () => unawaited(_showAddWorkspaceDialog(draft)),
          onRemoveWorkspace: (id) =>
              unawaited(_workspaceController.removeWorkspace(id)),
          onComplete: (prefix) => _completeForDraft(draft, prefix),
          agentOrder: workspace.orderedAgentKindsForHost(draft.hostKey),
          onSubmit: (prompt) => unawaited(_submitDraft(draft, prompt)),
        ),
      );
    }

    final session = workspace.sessionById(widget.tab.conversationId);
    if (session == null) {
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    if (_boundSessionId != session.id) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && widget.tab.conversationId == session.id) {
          _bindSession(session);
        }
      });
      return const Center(child: CircularProgressIndicator(strokeWidth: 2));
    }
    final previousStatus = _session?.status;
    _session = session;
    _syncTabMeta(session);
    if (previousStatus == MaidAgentStatus.running &&
        session.status == MaidAgentStatus.idle &&
        _queue.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || _sending || _queue.isEmpty) return;
        final next = _queue.removeAt(0);
        setState(() {});
        unawaited(_send(next.text));
      });
    }

    return MaidKitAppScaffold(
      body: LayoutBuilder(
        builder: (context, constraints) {
          final narrow = constraints.maxWidth < 720;
          return _buildDetail(context, session, servers, narrow: narrow);
        },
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
                row('agentHostHost'.tr(), session.hostName),
                row(
                  'agentHostRuntimeMode'.tr(),
                  session.isStructured
                      ? 'agentHostRuntimeStructured'.tr()
                      : 'agentHostRuntimeTmux'.tr(),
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
    final gutter = narrow ? MaidKitSpace.lg : MaidKitSpace.xxl;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 1120),
              child: Padding(
                padding: EdgeInsets.fromLTRB(gutter, 0, gutter, 0),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    Row(
                      children: [
                        Icon(
                          maidAgentIcon(session.kind),
                          size: 18,
                          color: scheme.primary,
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
                                style: theme.textTheme.titleSmall?.copyWith(
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              if (session.cwd?.isNotEmpty == true)
                                Text(
                                  maidAgentShortPath(session.cwd!),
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
                        if (!narrow) ...[
                          const SizedBox(width: MaidKitSpace.sm),
                          MaidAgentStatusBadge(status: session.status),
                        ],
                        if (interactive &&
                            session.status == MaidAgentStatus.running) ...[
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
                        if (server != null)
                          IconButton(
                            tooltip: 'fileManagerOpenTerminalHere'.tr(),
                            visualDensity: VisualDensity.compact,
                            onPressed: () => unawaited(
                              openTerminalSession(
                                context,
                                ref,
                                server,
                                initialDirectory: session.cwd,
                              ),
                            ),
                            icon: const Icon(
                              Symbols.terminal,
                              size: 18,
                              fill: 1,
                            ),
                          ),
                        if (server != null)
                          IconButton(
                            tooltip: 'agentHostFiles'.tr(),
                            visualDensity: VisualDensity.compact,
                            onPressed: () => ref
                                .read(terminalTabsProvider.notifier)
                                .openFileManagement(
                                  server,
                                  initialPath: session.cwd,
                                ),
                            icon: const Icon(
                              Symbols.folder_open,
                              size: 18,
                              fill: 1,
                            ),
                          ),
                        IconButton(
                          tooltip: 'agentHostTabChanges'.tr(),
                          visualDensity: VisualDensity.compact,
                          onPressed: () => _openGitReview(session),
                          icon: const Icon(
                            Symbols.difference,
                            size: 18,
                            fill: 1,
                          ),
                        ),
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
                                Clipboard.setData(
                                  ClipboardData(text: terminalText),
                                );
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
                                _bindSession(session);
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
                            if (hasTerminal)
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
                    const SizedBox(height: MaidKitSpace.sm),
                    Expanded(
                      child: _buildTimeline(
                        context,
                        session,
                        hasTerminal,
                        hasEvents,
                        terminalText,
                        terminalImages,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
        _buildComposerDock(
          context,
          session: session,
          interactive: interactive,
          narrow: narrow,
          hud: session.source == MaidAgentSource.daemon
              ? (_daemonHud ?? session.hud)
              : session.hud,
        ),
      ],
    );
  }

  /// The input end of the conversation: the composer on the bar that closes
  /// the pane, mirroring the assistant chat's dock.
  Widget _buildComposerDock(
    BuildContext context, {
    required MaidAgentSession session,
    required bool interactive,
    required bool narrow,
    MaidAgentHud? hud,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final gutter = narrow ? MaidKitSpace.lg : MaidKitSpace.xxl;
    final probing = ref
        .read(maidAgentWorkspaceProvider)
        .probingCapabilities(session.hostKey, session.kind);
    final commands = ref
        .read(maidAgentWorkspaceProvider)
        .commandsFor(session.id);
    return AnimatedContainer(
      duration: const Duration(milliseconds: 300),
      curve: Curves.easeOut,
      decoration: BoxDecoration(color: scheme.surfaceContainer),
      child: Material(
        type: MaterialType.transparency,
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 1120),
            child: Padding(
              padding: EdgeInsets.fromLTRB(gutter, 4, gutter, 8),
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  if (hud != null && hud.hasAnything) ...[
                    Padding(
                      padding: const EdgeInsets.fromLTRB(
                        MaidKitSpace.sm,
                        0,
                        MaidKitSpace.sm,
                        MaidKitSpace.xs,
                      ),
                      child: MaidAgentHudBar(hud: hud),
                    ),
                  ],
                  if (!interactive)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(
                        MaidKitSpace.sm,
                        0,
                        MaidKitSpace.sm,
                        MaidKitSpace.xs,
                      ),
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
                    capabilities: _workspaceController.capabilitiesFor(
                      session.hostKey,
                      session.kind,
                    ),
                    probingCapabilities: probing,
                    onRefreshCapabilities: () => unawaited(
                      _workspaceController.wakeCapabilities(
                        hostKey: session.hostKey,
                        serverId: session.serverId,
                        kind: session.kind,
                        cwd: session.cwd,
                        forceRefresh: true,
                      ),
                    ),
                    onModelChanged: (model) {
                      unawaited(
                        _workspaceController.updateSessionConfig(
                          session,
                          model: model,
                          clearModel: model == null,
                        ),
                      );
                    },
                    onReasoningEffortChanged: (effort) {
                      unawaited(
                        _workspaceController.updateSessionConfig(
                          session,
                          reasoningEffort: effort,
                          clearReasoningEffort: effort == null,
                        ),
                      );
                    },
                    onPermissionModeChanged: (mode) {
                      unawaited(
                        _workspaceController.updateSessionConfig(
                          session,
                          permissionMode: mode,
                        ),
                      );
                    },
                    commands: commands.isEmpty ? null : commands,
                    onSteerPrompt: _agentService.supportsSteering(session)
                        ? (text) => unawaited(_steer(session, text))
                        : null,
                    suggestions: _suggestions,
                    suggestionIndex: _suggestionIndex,
                    sentHistory: _sentHistory,
                    queuedPrompts: _queue,
                    diffAdditions: _gitStatus?.totalAdditions ?? 0,
                    diffDeletions: _gitStatus?.totalDeletions ?? 0,
                    hasDiffChanges: _gitStatus?.hasChanges == true,
                    onOpenChanges: () => _openGitReview(session),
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
                      setState(
                        () => _uploaded.removeWhere((item) => item.$2 == path),
                      );
                    },
                  ),
                ],
              ),
            ),
          ),
        ),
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
