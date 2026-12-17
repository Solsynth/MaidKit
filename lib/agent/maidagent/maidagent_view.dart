import 'dart:async';
import 'dart:convert';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/services.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/ansi_log_view.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/servers/terminal_tabs_provider.dart';
import 'package:maid_kit/theme.dart';

import 'maidagent_agents.dart';
import 'maidagent_composer.dart';
import 'maidagent_files_panel.dart';
import 'maidagent_models.dart';
import 'maidagent_providers.dart';
import 'maidagent_service.dart';
import 'maidagent_terminal.dart';

/// Host coding-agent sessions: discovered CLIs running in tmux (this device,
/// SSH hosts, or a MaidCafe daemon's `maidagent` module), their live terminal,
/// input/keys, inline images (Oh My Pi) and working-directory helpers.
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
  String? _selectedId;
  String _serverSignature = '';
  Timer? _scanTimer;

  String? _detailError;
  bool _detailLoading = false;
  List<MaidAgentEvent> _events = const [];
  String _terminalRaw = '';
  MaidAgentTerminalParse? _terminalParsed;
  int _cursor = 0;
  int _detailGeneration = 0;
  Timer? _terminalTimer;
  bool _capturing = false;

  List<MaidAgentFileEntry> _suggestions = const [];
  int _suggestionIndex = 0;
  Timer? _completeDebounce;
  bool _sending = false;
  final List<(String, String)> _uploaded = [];
  bool _showFiles = false;
  int _filesPanelKey = 0;

  MaidAgentService get _service => ref.read(maidAgentServiceProvider);

  @override
  void initState() {
    super.initState();
    _scanTimer = Timer.periodic(const Duration(seconds: 8), (_) {
      if (!_scanning && mounted) unawaited(_scan(silent: true));
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) unawaited(_scan());
    });
  }

  @override
  void dispose() {
    _scanTimer?.cancel();
    _stopDetail();
    _completeDebounce?.cancel();
    _input.dispose();
    _inputFocus.dispose();
    super.dispose();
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
      setState(() {
        _sessions = result.sessions;
        _hostErrors = result.hostErrors;
        _scanning = false;
        if (_selectedId != null &&
            !_sessions.any((session) => session.id == _selectedId)) {
          _stopDetail();
          _selectedId = null;
        }
      });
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
    _stopDetail();
    _completeDebounce?.cancel();
    setState(() {
      _selectedId = session?.id;
      _detailError = null;
      _detailLoading = session != null;
      _events = const [];
      _terminalRaw = '';
      _terminalParsed = null;
      _cursor = 0;
      _suggestions = const [];
      _suggestionIndex = 0;
      _uploaded.clear();
      _showFiles = false;
      _input.clear();
    });
    if (session == null) return;
    final generation = ++_detailGeneration;
    if (session.source == MaidAgentSource.daemon) {
      unawaited(_pollDaemon(session, generation));
    } else {
      _terminalTimer = Timer.periodic(
        const Duration(milliseconds: 450),
        (_) => unawaited(_captureTerminal(session, generation)),
      );
      unawaited(_captureTerminal(session, generation));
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

  Future<void> _send() async {
    final session = _selected;
    if (session == null || _sending) return;
    final text = _input.text;
    if (text.trim().isEmpty) return;
    setState(() => _sending = true);
    try {
      await _service.sendInput(session, text);
      if (!mounted) return;
      _input.clear();
      _dismissSuggestions();
      if (session.source != MaidAgentSource.daemon) {
        unawaited(_captureTerminal(session, _detailGeneration));
      }
    } catch (error) {
      _showError(error);
    } finally {
      if (mounted) setState(() => _sending = false);
    }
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
        if (_showFiles) _filesPanelKey++;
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
        // Completion is best-effort; a missing directory is not an error here.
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

  Future<void> _showNewSessionDialog() async {
    final servers = ref.read(serversProvider).asData?.value ?? const <Server>[];
    final hostChoices = <(int, String)>[
      (-1, 'agentHostThisDevice'.tr()),
      for (final server in servers)
        if (server.connectionType != ServerConnectionType.serial.name)
          (server.id, server.name),
    ];
    var hostId = -1;
    var kind = MaidAgentKind.codex;
    final cwd = TextEditingController(text: _selected?.cwd ?? '');
    final title = TextEditingController();
    final submitted = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => StatefulBuilder(
        builder: (context, setDialogState) => AlertDialog(
          title: Text('agentHostNew'.tr()),
          content: SizedBox(
            width: 420,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  DropdownButtonFormField<int>(
                    initialValue: hostId,
                    decoration: InputDecoration(
                      labelText: 'agentHostHost'.tr(),
                    ),
                    items: [
                      for (final (id, name) in hostChoices)
                        DropdownMenuItem(value: id, child: Text(name)),
                    ],
                    onChanged: (value) =>
                        setDialogState(() => hostId = value ?? -1),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  DropdownButtonFormField<MaidAgentKind>(
                    initialValue: kind,
                    decoration: InputDecoration(
                      labelText: 'agentHostAgent'.tr(),
                    ),
                    items: [
                      for (final definition in maidAgentDefinitions)
                        DropdownMenuItem(
                          value: definition.kind,
                          child: Text(
                            definition.supportsImages
                                ? '${definition.name} · images'
                                : definition.name,
                          ),
                        ),
                    ],
                    onChanged: (value) => setDialogState(
                      () => kind = value ?? MaidAgentKind.codex,
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  TextField(
                    controller: cwd,
                    decoration: InputDecoration(
                      labelText: 'agentHostCwd'.tr(),
                      hintText: '/home/user/project',
                    ),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                  TextField(
                    controller: title,
                    decoration: InputDecoration(
                      labelText: 'agentHostTitleField'.tr(),
                    ),
                  ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(dialogContext).pop(false),
              child: Text('agentHostCancel'.tr()),
            ),
            FilledButton(
              onPressed: () => Navigator.of(dialogContext).pop(true),
              child: Text('agentHostStart'.tr()),
            ),
          ],
        ),
      ),
    );
    final cwdValue = cwd.text.trim();
    final titleValue = title.text.trim();
    cwd.dispose();
    title.dispose();
    if (submitted != true || !mounted) return;
    if (cwdValue.isEmpty) {
      _showError('agentHostCwdRequired'.tr());
      return;
    }
    try {
      await _service.start(
        serverId: hostId == -1 ? null : hostId,
        kind: kind,
        cwd: cwdValue,
        title: titleValue.isEmpty ? null : titleValue,
      );
      if (!mounted) return;
      await _scan();
      if (!mounted) return;
      final match = _sessions
          .where(
            (session) =>
                session.kind == kind &&
                session.managed &&
                (hostId == -1
                    ? session.source == MaidAgentSource.local
                    : session.serverId == hostId),
          )
          .firstOrNull;
      if (match != null) _select(match);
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

  @override
  Widget build(BuildContext context) {
    final servers =
        ref.watch(serversProvider).asData?.value ?? const <Server>[];
    final sessions =
        ref.watch(sessionsProvider).asData?.value ?? const <SshSessionInfo>[];
    ref.watch(maidAgentServiceProvider);
    _syncSignature(servers, sessions);
    final selected = _selected;
    return LayoutBuilder(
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
    );
  }

  Widget _buildSidebar(BuildContext context, {required bool narrow}) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final query = _query.trim().toLowerCase();
    final filtered = [
      for (final session in _sessions)
        if (query.isEmpty ||
            session.title.toLowerCase().contains(query) ||
            session.hostName.toLowerCase().contains(query) ||
            (session.cwd?.toLowerCase().contains(query) ?? false) ||
            maidAgentDisplayName(session.kind).toLowerCase().contains(query))
          session,
    ];
    final grouped = <String, List<MaidAgentSession>>{};
    for (final session in filtered) {
      grouped.putIfAbsent(session.hostName, () => []).add(session);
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
              Icon(Symbols.smart_toy, size: 18, color: scheme.primary),
              const SizedBox(width: MaidKitSpace.xs),
              Expanded(
                child: Text(
                  'agentHostAgents'.tr(),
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
                onPressed: _showNewSessionDialog,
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
                    icon: Symbols.smart_toy,
                    title: 'agentHostEmpty'.tr(),
                    description: 'agentHostEmptyHint'.tr(),
                    action: FilledButton.tonalIcon(
                      onPressed: _showNewSessionDialog,
                      icon: const Icon(Symbols.add, size: 16),
                      label: Text('agentHostNew'.tr()),
                    ),
                  )
                : ListView(
                    padding: EdgeInsets.zero,
                    children: [
                      for (final entry in grouped.entries) ...[
                        Padding(
                          padding: const EdgeInsets.fromLTRB(
                            MaidKitSpace.xs,
                            MaidKitSpace.sm,
                            MaidKitSpace.xs,
                            MaidKitSpace.xs,
                          ),
                          child: Text(
                            entry.key.toUpperCase(),
                            style: theme.textTheme.labelSmall?.copyWith(
                              fontWeight: FontWeight.w700,
                              letterSpacing: 1.1,
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                        ),
                        for (final session in entry.value)
                          _SessionTile(
                            session: session,
                            selected: session.id == _selectedId,
                            onTap: () => _select(session),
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
    return Container(
      decoration: BoxDecoration(
        color: theme.colorScheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(MaidKitRadius.md),
      ),
      child: MaidKitEmptyState(
        icon: Symbols.terminal,
        title: 'agentHostEmpty'.tr(),
        description: 'agentHostEmptyDetail'.tr(),
        action: FilledButton.tonalIcon(
          onPressed: _showNewSessionDialog,
          icon: const Icon(Symbols.add, size: 16),
          label: Text('agentHostNew'.tr()),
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
    final interactive =
        session.tmuxSession != null && session.tmuxSession!.isNotEmpty;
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
                    Text(
                      session.title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleSmall?.copyWith(
                        fontWeight: FontWeight.w700,
                      ),
                    ),
                    Text(
                      [
                        definition.name,
                        session.hostName,
                        if (session.cwd?.isNotEmpty == true) session.cwd!,
                      ].join(' · '),
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
              ),
              if (session.supportsImages)
                Padding(
                  padding: const EdgeInsets.only(right: MaidKitSpace.xs),
                  child: Tooltip(
                    message: 'agentHostImagesSupported'.tr(),
                    child: Icon(
                      Symbols.image,
                      size: 16,
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ),
              if (session.attached)
                Padding(
                  padding: const EdgeInsets.only(right: MaidKitSpace.xs),
                  child: Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('agentHostAttached'.tr()),
                    padding: EdgeInsets.zero,
                  ),
                ),
              if (server != null &&
                  session.tmuxSession != null &&
                  session.tmuxSession!.isNotEmpty)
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
                tooltip: 'agentHostFiles'.tr(),
                visualDensity: VisualDensity.compact,
                onPressed: () => setState(() => _showFiles = !_showFiles),
                icon: Icon(
                  _showFiles ? Symbols.folder_open : Symbols.folder,
                  size: 18,
                ),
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
          Expanded(
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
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
                if (_showFiles) ...[
                  const SizedBox(width: MaidKitSpace.sm),
                  MaidAgentFilesPanel(
                    key: ValueKey('${session.id}:$_filesPanelKey'),
                    session: session,
                    service: _service,
                    onUploaded: (path) {
                      if (!mounted) return;
                      _insertText(path);
                    },
                    onClose: () => setState(() => _showFiles = false),
                  ),
                ],
              ],
            ),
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
            suggestions: _suggestions,
            suggestionIndex: _suggestionIndex,
            onChanged: _onInputChanged,
            onSend: _send,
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
        icon: Symbols.terminal,
        title: 'agentHostWaiting'.tr(),
        description: 'agentHostWaitingHint'.tr(),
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
            child: ListView.separated(
              padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
              itemCount: _events.length,
              separatorBuilder: (_, _) =>
                  const SizedBox(height: MaidKitSpace.xs),
              itemBuilder: (context, index) =>
                  _EventCard(event: _events[index]),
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

class _SessionTile extends StatelessWidget {
  const _SessionTile({
    required this.session,
    required this.selected,
    required this.onTap,
  });

  final MaidAgentSession session;
  final bool selected;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final subtitle = session.cwd?.isNotEmpty == true
        ? session.cwd!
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
                Icon(
                  _agentIcon(session.kind),
                  size: 18,
                  color: selected ? scheme.primary : scheme.onSurfaceVariant,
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
                if (session.supportsImages)
                  Padding(
                    padding: const EdgeInsets.only(left: MaidKitSpace.xs),
                    child: Icon(
                      Symbols.image,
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

class _EventCard extends StatelessWidget {
  const _EventCard({required this.event});

  final MaidAgentEvent event;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final isTool = event.kind == MaidAgentEventKind.tool;
    return Container(
      padding: const EdgeInsets.all(MaidKitSpace.sm),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh.withValues(alpha: 0.6),
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (event.title != null || event.role != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 4),
              child: Text(
                [
                  if (event.role != null) event.role!,
                  if (event.title != null) event.title!,
                ].join(' · '),
                style: theme.textTheme.labelSmall?.copyWith(
                  fontWeight: FontWeight.w700,
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
          if (event.text.isNotEmpty)
            SelectableText(
              event.text,
              style: theme.textTheme.bodySmall?.copyWith(
                fontFamily: isTool ? MaidKitFonts.mono : null,
              ),
            ),
          if (event.images.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: MaidKitSpace.xs),
              child: Wrap(
                spacing: MaidKitSpace.xs,
                runSpacing: MaidKitSpace.xs,
                children: [
                  for (final image in event.images)
                    MaidAgentImageCard(image: image, maxHeight: 200),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
