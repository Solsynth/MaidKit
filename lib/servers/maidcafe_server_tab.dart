import 'dart:async';
import 'dart:math' as math;

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter_code_editor/flutter_code_editor.dart';
import 'package:highlight/languages/bash.dart' as bash;
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/shared/presentation/deploy_terminal.dart';
import 'package:maid_kit/shared/presentation/ansi_log_view.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/shared/presentation/icon_label_tab.dart';
import 'package:maid_kit/shared/presentation/island_section.dart';
import 'package:maid_kit/theme.dart';
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:skeletonizer/skeletonizer.dart';
import 'package:material_ui/material_ui.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'maidcafe_config.dart';
import 'maidcafe_config_editor.dart';
import 'maidcafe_endpoint_section.dart';
import 'maidcafe_health_section.dart';
import 'maidcafe_install.dart';
import 'maidcafe_metrics_history_section.dart';
import 'maidcafe_priv.dart';
import 'maidcafe_uninstall.dart';
import 'maidcafe_stream.dart';
import 'maidcafe_session_registry.dart';
import 'maidcafe_uploads_tab.dart';
import 'maidcafe_service.dart';
import 'server_models.dart';
import 'terminal_tabs_provider.dart';
import 'server_providers.dart';

import 'package:solsynth_express/solsynth_express.dart';

final maidCafeActionsProvider =
    NotifierProvider<
      MaidCafeActionsNotifier,
      Map<int, List<MaidCafeActionDefinition>>
    >(MaidCafeActionsNotifier.new);

class MaidCafeActionsNotifier
    extends Notifier<Map<int, List<MaidCafeActionDefinition>>> {
  @override
  Map<int, List<MaidCafeActionDefinition>> build() => const {};

  List<MaidCafeActionDefinition> forServer(int serverId) =>
      state[serverId] ?? const [];

  void setForServer(int serverId, List<MaidCafeActionDefinition> actions) {
    state = {...state, serverId: List.unmodifiable(actions)};
  }
}

enum MaidCafeTabMode { installation, payload }

enum _MaidCafeState { checking, notInstalled, unavailable, running, conflict }

/// Selects one download channel without dismissing the parent sheet.
class MaidCafeInstallChannelPicker extends StatelessWidget {
  const MaidCafeInstallChannelPicker({
    super.key,
    required this.channels,
    required this.selected,
    required this.onSelected,
  });

  final List<DistributionChannel> channels;

  /// Currently selected channel name, if any.
  final String? selected;

  /// Called when the user taps a channel; the picker does not pop itself.
  final ValueChanged<String> onSelected;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return SizedBox(
      height: math.min(280.0, channels.length * 72.0),
      child: ListView.separated(
        itemCount: channels.length,
        separatorBuilder: (_, index) =>
            const SizedBox(height: MaidKitSpace.xxs),
        itemBuilder: (context, index) {
          final channel = channels[index];
          final release = channel.latest;
          final isSelected = channel.name == selected;
          return ListTile(
            leading: Icon(
              isSelected
                  ? Symbols.radio_button_checked
                  : Symbols.radio_button_unchecked,
              color: isSelected ? scheme.primary : scheme.onSurfaceVariant,
            ),
            title: Text(channel.name),
            subtitle: release == null ? null : Text(release.tagName),
            selected: isSelected,
            onTap: () => onSelected(channel.name),
          );
        },
      ),
    );
  }
}

/// MaidCafe installation management or the standalone payload workspace.
class MaidCafeServerTab extends ConsumerStatefulWidget {
  const MaidCafeServerTab({
    super.key,
    required this.server,
    required this.connected,
    required this.connectionError,
    required this.onConnect,
    this.mode = MaidCafeTabMode.installation,
  });

  final Server server;
  final bool connected;
  final String? connectionError;
  final Future<void> Function() onConnect;
  final MaidCafeTabMode mode;

  @override
  ConsumerState<MaidCafeServerTab> createState() => _MaidCafeServerTabState();
}

class _MaidCafeServerTabState extends ConsumerState<MaidCafeServerTab>
    with AutomaticKeepAliveClientMixin {
  late final TextEditingController _newActionNameController;
  late final TextEditingController _newActionDisplayNameController;
  late final CodeController _newActionController;
  late final FocusNode _newActionFocusNode;
  late final TextEditingController _newActionCwdController;
  late final TextEditingController _newActionUserController;
  late final TextEditingController _newActionTimeoutController;
  Map<String, String> _newActionEnvironment = {};
  var _showComposer = false;
  // Last values supplied for an action's {{ name }} template variables, so
  // re-runs start from the previous invocation.
  final Map<String, Map<String, String>> _actionVariableValues = {};
  late final TextEditingController _portController;
  late final TextEditingController _daemonIdController;
  late final TextEditingController _versionController;
  late final TextEditingController _listenHostController;
  late final TextEditingController _cloudUrlController;
  late final TextEditingController _cloudSecretController;
  late final TextEditingController _metricsSecretController;
  late final TextEditingController _metricsIntervalController;
  late final TextEditingController _terminalSecretController;
  late final TextEditingController _terminalOriginsController;
  late final TextEditingController _terminalUsersController;

  /// `daemon.terminal.enabled` as the editor has it, and whether the daemon's
  /// configuration stated it — an untouched switch must not be written back as
  /// "off" for a daemon that never mentioned it.
  bool _terminalEnabled = false;
  bool _terminalEnabledKnown = false;

  /// `daemon.terminal.relay.enabled`, the daemon's opt-in for sessions the
  /// cloud hands over. Saving also mirrors it onto the cloud's daemon record,
  /// which refuses to mint a relayed session until it is set.
  bool _terminalRelayEnabled = false;
  bool _terminalRelayEnabledKnown = false;
  late final TextEditingController _logsIntervalController;
  late final TextEditingController _requestTimeoutController;
  late final TextEditingController _scriptTimeoutController;
  late final TextEditingController _slowOpTimeoutController;
  late final TextEditingController _maxBodyBytesController;
  late final TextEditingController _maxConcurrentRunsController;
  late final MaidCafeSessionRegistry _sessionRegistry;
  MaidCafeStreamSession? _stream;
  var _streamGeneration = 0;

  /// Identifies the probe run that owns the state now. A reconnect can start
  /// a second probe while an earlier one is still working; the stale run must
  /// neither flip a live installation back to a failure nor close the stream
  /// the newer run opened.
  var _probeGeneration = 0;

  /// Whether the one automatic re-probe for this connection has been spent.
  /// A transient failure right after a tab reopens — the SSH transport still
  /// settling — heals on its own; anything later is retried by hand.
  var _autoProbeSpent = false;
  Timer? _autoRetry;
  var _busy = false;
  var _metricsRefreshTrigger = 0;
  var _transport = 'http';
  String? _message;
  var _state = _MaidCafeState.checking;
  String? _streamVersion;
  String? _latestVersion;
  List<MaidCafeActionDefinition>? _savedActions;

  /// The file roots the daemon serves, as loaded from its configuration. Null
  /// until a configuration has been read: a tab that has not read one must not
  /// claim the host has no roots, because saving that claim would delete the
  /// section an operator wrote by hand.
  List<MaidCafeFileRoot>? _fileRoots;
  List<MaidCafeFileRoot>? _savedFileRoots;
  var _showRootComposer = false;
  String? _runningActionName;
  // Alarm thresholds declared in the daemon's alarmsDir fragments. Edited
  // here (the daemon evaluates them locally) and deployed with the config.
  List<MaidCafeAlarmDefinition> _alarms = const [];
  // Raw current /etc/maidcafe/config.toml text, for patch-based saves that
  // preserve everything the app does not model.
  String _serverConfigText = '';
  MaidCafeDaemonConfig? _daemonConfig;
  var _configGeneration = 0;
  final Map<String, Map<String, dynamic>> _actionResults = {};
  List<MaidCafeAuditEntry> _auditEntries = const [];
  var _auditLoading = false;
  String? _auditError;
  String? _auditFilter;
  // Guards the build-time auto-load: empty entries are a legitimate state
  // (no runs yet, or the daemon lacks the endpoint), so the trigger must
  // fire once per stream, not on every rebuild — otherwise each failed or
  // empty fetch reschedules itself and the progress bar flashes forever.
  var _auditLoaded = false;

  List<MaidCafeActionDefinition> get _actions =>
      ref.read(maidCafeActionsProvider.notifier).forServer(widget.server.id);

  // The SSH tunnel to the local daemon must outlive tab switches inside the
  // server detail page; keep this state mounted until that page goes away.
  @override
  bool get wantKeepAlive => true;

  @override
  void initState() {
    super.initState();
    _sessionRegistry = ref.read(maidCafeSessionRegistryProvider);
    _sessionRegistry.retain(widget.server);
    _newActionNameController = TextEditingController();
    _newActionDisplayNameController = TextEditingController();
    _newActionController = CodeController(language: bash.bash);
    _newActionFocusNode = FocusNode();
    _newActionCwdController = TextEditingController();
    _newActionUserController = TextEditingController();
    _newActionTimeoutController = TextEditingController();
    final cachedPort = _cachedMaidCafePort(widget.server);
    _portController = TextEditingController(
      text: cachedPort == null ? '' : '$cachedPort',
    );
    _daemonIdController = TextEditingController(
      text: 'maidkit-${widget.server.id}',
    );
    _versionController = TextEditingController();
    _listenHostController = TextEditingController(text: '127.0.0.1');
    _cloudUrlController = TextEditingController();
    _cloudSecretController = TextEditingController();
    _metricsSecretController = TextEditingController();
    _metricsIntervalController = TextEditingController(text: '1m');
    _terminalSecretController = TextEditingController();
    _terminalOriginsController = TextEditingController();
    _terminalUsersController = TextEditingController();
    _logsIntervalController = TextEditingController(text: '30s');
    _requestTimeoutController = TextEditingController(text: '10s');
    _scriptTimeoutController = TextEditingController(text: '30s');
    _slowOpTimeoutController = TextEditingController(text: '30m');
    _maxBodyBytesController = TextEditingController(text: '65536');
    _maxConcurrentRunsController = TextEditingController(text: '4');
    if (widget.connected) {
      Future<void>.microtask(_probeInstallation);
    }
  }

  @override
  void didUpdateWidget(MaidCafeServerTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!widget.connected && oldWidget.connected) {
      _closeStream();
      _autoRetry?.cancel();
      setState(() => _state = _MaidCafeState.checking);
    } else if (widget.connected && !oldWidget.connected) {
      _autoProbeSpent = false;
      Future<void>.microtask(_probeInstallation);
    }
  }

  @override
  void dispose() {
    _newActionNameController.dispose();
    _newActionDisplayNameController.dispose();
    _newActionController.dispose();
    _newActionFocusNode.dispose();
    _newActionCwdController.dispose();
    _newActionUserController.dispose();
    _newActionTimeoutController.dispose();
    _portController.dispose();
    _daemonIdController.dispose();
    _versionController.dispose();
    _listenHostController.dispose();
    _cloudUrlController.dispose();
    _cloudSecretController.dispose();
    _metricsSecretController.dispose();
    _metricsIntervalController.dispose();
    _terminalSecretController.dispose();
    _terminalOriginsController.dispose();
    _terminalUsersController.dispose();
    _logsIntervalController.dispose();
    _requestTimeoutController.dispose();
    _scriptTimeoutController.dispose();
    _slowOpTimeoutController.dispose();
    _maxBodyBytesController.dispose();
    _maxConcurrentRunsController.dispose();
    _autoRetry?.cancel();
    _closeStream();
    _sessionRegistry.release(widget.server);
    super.dispose();
  }

  void _closeStream() {
    _streamGeneration++;
    _stream = null;
    _sessionRegistry.invalidate(widget.server);
  }

  Future<String?> _sudoPassword() async {
    final credential = await ref
        .read(serverRepositoryProvider)
        .credentialFor(widget.server);
    return credential.type == CredentialType.password
        ? credential.password
        : null;
  }

  int? _configuredPort() {
    final value = int.tryParse(_portController.text.trim());
    return value != null && value >= maidCafeMinimumPort && value <= 65535
        ? value
        : null;
  }

  /// The daemon terminal origins, one per line in the editor.
  List<String> get _terminalOrigins => _terminalOriginsController.text
      .split('\n')
      .map((line) => line.trim())
      .where((line) => line.isNotEmpty)
      .toList();

  /// The accounts a daemon terminal may open as, one per line in the editor.
  /// Empty means the daemon's own account is the only account a session can be.
  List<String> get _terminalUsers => _terminalUsersController.text
      .split('\n')
      .map((line) => line.trim())
      .where((line) => line.isNotEmpty)
      .toList();

  int _configInt(TextEditingController controller, int fallback) =>
      int.tryParse(controller.text.trim()) ?? fallback;

  String _configText(TextEditingController controller, String fallback) {
    final value = controller.text.trim();
    return value.isEmpty ? fallback : value;
  }

  Future<int> _resolveMaidCafePort({bool refreshRemote = false}) async {
    final cached = _cachedMaidCafePort(widget.server);
    if (!refreshRemote && cached != null) return cached;
    final remote = await readMaidCafeListenPort(
      manager: ref.read(connectionManagerProvider),
      server: widget.server,
      sudoPassword: await _sudoPassword(),
    ).catchError((_) => null);
    final port = remote ?? cached ?? _configuredPort() ?? maidCafeDefaultPort;
    if (mounted) _portController.text = '$port';
    if (remote != null && mounted) {
      await ref
          .read(serverRepositoryProvider)
          .updateMaidCafeConfig(
            widget.server,
            daemonUrl: 'http://127.0.0.1:$remote',
          );
    }
    return port;
  }

  Future<void> _cacheMaidCafePort(int port) async {
    await ref
        .read(serverRepositoryProvider)
        .updateMaidCafeConfig(
          widget.server,
          daemonUrl: 'http://127.0.0.1:$port',
        );
  }

  Future<void> _loadDaemonConfig() async {
    final config = await readMaidCafeConfig(
      manager: ref.read(connectionManagerProvider),
      server: widget.server,
      sudoPassword: await _sudoPassword(),
    );
    if (!mounted) return;
    void setText(TextEditingController controller, String? value) {
      if (value != null && value.isNotEmpty) controller.text = value;
    }

    setText(_daemonIdController, config.id);
    setText(_versionController, config.version);
    setText(_listenHostController, config.listenHost);
    setText(_cloudUrlController, config.cloudUrl);
    setText(_cloudSecretController, config.cloudSecret);
    setText(_metricsSecretController, config.apiSecret);
    setText(_metricsIntervalController, config.metricsInterval);
    setText(_logsIntervalController, config.logsInterval);
    setText(_requestTimeoutController, config.requestTimeout);
    setText(_scriptTimeoutController, config.scriptTimeout);
    setText(_slowOpTimeoutController, config.slowOpTimeout);
    setText(_terminalSecretController, config.terminalSecret);
    if (config.terminalAllowedOrigins.isNotEmpty) {
      _terminalOriginsController.text = config.terminalAllowedOrigins.join(
        '\n',
      );
    } else {
      // Seed the hosted web build's origin: a browser with no allowed origin
      // can never attach, and this is the one users start from.
      _terminalOriginsController.text = maidCafeDefaultTerminalOrigins.join(
        '\n',
      );
    }
    _terminalEnabledKnown = config.terminalEnabled != null;
    _terminalEnabled = config.terminalEnabled ?? false;
    if (config.terminalUsers.isNotEmpty) {
      _terminalUsersController.text = config.terminalUsers.join('\n');
    }
    _terminalRelayEnabledKnown = config.terminalRelayEnabled != null;
    _terminalRelayEnabled = config.terminalRelayEnabled ?? false;
    if (config.maxBodyBytes != null) {
      _maxBodyBytesController.text = '${config.maxBodyBytes}';
    }
    if (config.maxConcurrentRuns != null) {
      _maxConcurrentRunsController.text = '${config.maxConcurrentRuns}';
    }
    if (config.transport == 'stdio' || config.transport == 'http') {
      _transport = config.transport!;
    }
    _fileRoots = List.unmodifiable(config.fileRoots);
    _savedFileRoots = _fileRoots;
    ref
        .read(maidCafeActionsProvider.notifier)
        .setForServer(widget.server.id, config.actions);
    _savedActions = List.unmodifiable(config.actions);
    _actionResults.clear();
    _serverConfigText = config.configText;
    _daemonConfig =
        config.daemonConfig ??
        MaidCafeDaemonConfig.fromAccessValues(
          id: config.id ?? '',
          version: config.version,
          transport: config.transport,
          listenHost: config.listenHost,
          port: config.port,
          apiSecret: config.apiSecret,
          cloudUrl: config.cloudUrl,
          cloudSecret: config.cloudSecret,
          metricsInterval: config.metricsInterval,
          logsInterval: config.logsInterval,
          requestTimeout: config.requestTimeout,
          scriptTimeout: config.scriptTimeout,
          slowOpTimeout: config.slowOpTimeout,
          maxBodyBytes: config.maxBodyBytes,
          maxConcurrentRuns: config.maxConcurrentRuns,
          terminalSecret: config.terminalSecret,
          terminalOrigins: config.terminalAllowedOrigins,
          terminalUsers: config.terminalUsers,
          terminalEnabled: config.terminalEnabled,
          terminalRelayEnabled: config.terminalRelayEnabled,
          fileRoots: config.fileRoots,
          priv: config.priv,
        );
    _configGeneration++;
    _alarms = List.unmodifiable(config.alarms);
  }

  /// Re-derives the installation state from the server.
  ///
  /// Only the newest run may write state: a reconnect can start a second
  /// probe while an earlier one is still working, and the stale run must
  /// neither flip a live installation back to a failure nor close the
  /// stream the newer run opened. Only a completed check that saw no managed
  /// marker may claim "not installed"; every other failure lands on the
  /// unavailable prompt, because an unreachable daemon is not an uninstalled
  /// one.
  Future<void> _probeInstallation() async {
    if (!mounted || !widget.connected || _busy) return;
    final generation = ++_probeGeneration;
    bool stillCurrent() =>
        mounted && generation == _probeGeneration && widget.connected;
    setState(() {
      _state = _MaidCafeState.checking;
      _message = null;
    });
    var managed = false;
    try {
      final existing = await detectMaidCafeInstallation(
        manager: ref.read(connectionManagerProvider),
        serverId: widget.server.id,
      ).timeout(const Duration(seconds: 20));
      if (!stillCurrent()) return;
      managed = existing.contains('managed');
      final conflicts = managed
          ? const <String>[]
          : existing.where((entry) => entry != 'managed').toList();
      if (!managed && conflicts.isNotEmpty) {
        setState(() {
          _state = _MaidCafeState.conflict;
          _message =
              '${'maidCafeExistingInstallation'.tr()}\n'
              '${conflicts.join('\n')}';
        });
        return;
      }
      if (!managed) {
        setState(() => _state = _MaidCafeState.notInstalled);
        return;
      }
      await _loadDaemonConfig();
      if (!stillCurrent()) return;
      final port = await _resolveMaidCafePort(refreshRemote: true);
      if (!stillCurrent()) return;
      // The session registry swallows open failures into a null session, so
      // a down daemon makes _openStream return false instead of throwing;
      // without this branch the tab would stay on `checking` forever. The
      // timeout only guards a hung SSH forward, never the happy path.
      final opened = await _openStream(
        port: port,
        force: true,
      ).timeout(const Duration(seconds: 45));
      if (!stillCurrent()) return;
      if (opened) {
        setState(() => _state = _MaidCafeState.running);
        Future<void>.microtask(_refreshMetrics);
      } else {
        _closeStream();
        _failProbe(managed);
      }
    } catch (error) {
      if (!stillCurrent()) return;
      _closeStream();
      _failProbe(managed);
    }
  }

  /// Lands the probe on `unavailable` rather than a false "not installed":
  /// the check failed, or the detected daemon did not answer, and either way
  /// the service may well be running. One automatic re-probe is allowed per
  /// connection so a transport that was still settling when the tab opened
  /// heals without the user having to notice.
  void _failProbe(bool managed) {
    setState(() {
      _state = _MaidCafeState.unavailable;
      _message = managed
          ? 'maidCafeInstallationUnavailable'.tr()
          : 'maidCafeInstallationCheckFailed'.tr();
    });
    if (_autoProbeSpent) return;
    _autoProbeSpent = true;
    _autoRetry?.cancel();
    _autoRetry = Timer(const Duration(seconds: 3), () {
      if (mounted && widget.connected) _probeInstallation();
    });
  }

  void _stageAction(MaidCafeActionDefinition action) {
    // Cards pass copyWith instances, so identity never matches the stored
    // list; the slug is the stable key (uniqueness is enforced on add).
    ref.read(maidCafeActionsProvider.notifier).setForServer(widget.server.id, [
      for (final current in _actions)
        current.name == action.name ? action : current,
    ]);
    // The provider is read (not watched) so changes only land on screen when
    // the widget rebuilds; without this, toggle chips and the dirty footer
    // never reflect a staged edit.
    setState(() {});
  }

  void _addAction() {
    final name = _newActionNameController.text.trim();
    final script = _newActionController.text;
    if (!RegExp(r'^[A-Za-z0-9._-]+$').hasMatch(name)) {
      setState(() => _message = 'maidCafeActionNameInvalid'.tr());
      return;
    }
    if (_actions.any((action) => action.name == name)) {
      setState(() => _message = 'maidCafeActionNameUnique'.tr());
      return;
    }
    if (script.trim().isEmpty) {
      setState(() => _message = 'maidCafeActionScriptRequired'.tr());
      return;
    }
    final workingDirectory = _newActionCwdController.text.trim();
    if (workingDirectory.isNotEmpty && !workingDirectory.startsWith('/')) {
      setState(() => _message = 'maidCafeActionCwdInvalid'.tr());
      return;
    }
    final user = _newActionUserController.text.trim();
    if (user.isNotEmpty &&
        !RegExp(r'^[A-Za-z_][A-Za-z0-9_.-]*$').hasMatch(user)) {
      setState(() => _message = 'maidCafeActionUserInvalid'.tr());
      return;
    }
    final scriptTimeout = _newActionTimeoutController.text.trim();
    if (scriptTimeout.isNotEmpty &&
        !RegExp(r'^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$')
            .hasMatch(scriptTimeout)) {
      setState(() => _message = 'maidCafeActionTimeoutInvalid'.tr());
      return;
    }
    for (final key in _newActionEnvironment.keys) {
      if (!RegExp(r'^[A-Za-z_][A-Za-z0-9_]*$').hasMatch(key)) {
        setState(() => _message = 'maidCafeActionEnvKeyInvalid'.tr());
        return;
      }
    }
    ref.read(maidCafeActionsProvider.notifier).setForServer(widget.server.id, [
      ..._actions,
      MaidCafeActionDefinition(
        name: name,
        script: script,
        displayName: _newActionDisplayNameController.text.trim().isEmpty
            ? null
            : _newActionDisplayNameController.text.trim(),
        workingDirectory: workingDirectory.isEmpty ? null : workingDirectory,
        user: user.isEmpty ? null : user,
        scriptTimeout: scriptTimeout.isEmpty ? null : scriptTimeout,
        environment: Map.unmodifiable(_newActionEnvironment),
      ),
    ]);
    setState(() {
      _newActionNameController.clear();
      _newActionDisplayNameController.clear();
      _newActionController.text = '';
      _newActionCwdController.clear();
      _newActionUserController.clear();
      _newActionTimeoutController.clear();
      _newActionEnvironment = {};
      _showComposer = false;
      _message = null;
    });
  }

  void _removeAction(MaidCafeActionDefinition action) {
    ref.read(maidCafeActionsProvider.notifier).setForServer(widget.server.id, [
      for (final current in _actions)
        if (!identical(current, action)) current,
    ]);
    _actionResults.remove(action.name);
  }

  /// The roots to write on save: null while none has been read, so an
  /// unread configuration is never replaced with an empty section.
  List<MaidCafeFileRoot>? get _fileRootsForSave => _fileRoots;

  void _addFileRoot(MaidCafeFileRoot root) {
    final current = _fileRoots ?? const <MaidCafeFileRoot>[];
    _fileRoots = List.unmodifiable([...current, root]);
    setState(() {
      _showRootComposer = false;
      _message = null;
    });
  }

  void _removeFileRoot(int index) {
    final current = _fileRoots;
    if (current == null || index < 0 || index >= current.length) return;
    _fileRoots = List.unmodifiable([
      for (var i = 0; i < current.length; i++)
        if (i != index) current[i],
    ]);
    setState(() => _message = null);
  }

  void _stageFileRoot(int index, MaidCafeFileRoot root) {
    final current = _fileRoots;
    if (current == null || index < 0 || index >= current.length) return;
    _fileRoots = List.unmodifiable([
      for (var i = 0; i < current.length; i++) i == index ? root : current[i],
    ]);
    // The provider is read rather than watched elsewhere, so an explicit
    // rebuild is what keeps the dirty footer honest while editing.
    setState(() {});
  }

  void _discardFileRootChanges() {
    final saved = _savedFileRoots;
    if (saved == null) return;
    setState(() {
      _fileRoots = saved;
      _showRootComposer = false;
      _message = null;
    });
  }

  bool get _fileRootsDirty {
    final saved = _savedFileRoots;
    final current = _fileRoots;
    if (current == null) return false;
    if (saved == null) return current.isNotEmpty;
    if (saved.length != current.length) return true;
    for (var i = 0; i < saved.length; i++) {
      if (!_sameFileRoot(saved[i], current[i])) return true;
    }
    return false;
  }

  bool _sameFileRoot(MaidCafeFileRoot a, MaidCafeFileRoot b) =>
      a.path == b.path &&
      a.privileged == b.privileged &&
      a.profile == b.profile &&
      a.modes.join(',') == b.modes.join(',');

  void _discardActionChanges() {
    final saved = _savedActions;
    if (saved == null) return;
    ref
        .read(maidCafeActionsProvider.notifier)
        .setForServer(widget.server.id, saved);
    _actionResults.clear();
    setState(() => _message = null);
  }

  bool get _actionsDirty {
    final saved = _savedActions;
    if (saved == null) return _actions.isNotEmpty;
    if (saved.length != _actions.length) return true;
    for (var i = 0; i < saved.length; i++) {
      if (!_sameAction(saved[i], _actions[i])) return true;
    }
    return false;
  }

  bool _sameAction(MaidCafeActionDefinition a, MaidCafeActionDefinition b) =>
      a.name == b.name &&
      a.script == b.script &&
      a.enabled == b.enabled &&
      a.notifyOnSuccess == b.notifyOnSuccess &&
      a.notifyOnFailure == b.notifyOnFailure &&
      a.displayName == b.displayName &&
      a.workingDirectory == b.workingDirectory &&
      a.user == b.user &&
      a.scriptTimeout == b.scriptTimeout &&
      _sameEnvironment(a.environment, b.environment);

  bool _sameEnvironment(Map<String, String> a, Map<String, String> b) {
    if (a.length != b.length) return false;
    for (final entry in a.entries) {
      if (b[entry.key] != entry.value) return false;
    }
    return true;
  }

  /// Header caption for the live stream, or null when there is nothing to
  /// say: the running state is already visible below, so only the daemon's
  /// version earns a second line.
  String? _streamVersionLabel(MaidCafeStreamSession stream) {
    final version = stream.version?.trim();
    if (version == null || version.isEmpty) return null;
    return '${'maidCafeVersion'.tr()} $version';
  }

  Future<bool> _openStream({int? port, bool force = false}) async {
    final generation = ++_streamGeneration;
    final repository = ref.read(serverRepositoryProvider);
    final apiSecret = await repository.maidCafeMetricsSecretFor(widget.server);
    final resolvedPort = port ?? await _resolveMaidCafePort();
    final stream = await _sessionRegistry.sessionFor(
      widget.server,
      port: resolvedPort,
      force: force,
    );
    if (stream == null) return false;
    try {
      await stream.health();
      if (!mounted || !widget.connected || generation != _streamGeneration) {
        // The session is shared with the realtime tabs; the registry owns its
        // lifecycle, so a stale open is simply abandoned.
        return false;
      }
      if (mounted) {
        setState(() {
          _stream = stream;
          _streamVersion = _streamVersionLabel(stream);
          // A fresh stream may be a (re)started daemon; let the next build
          // of the actions tab reload the audit log once.
          _auditLoaded = false;
        });
        // The daemon's config secret is authoritative. Persist it when the
        // stored one was stale so later connections skip the auth fallback;
        // failure here only costs one retried connection later.
        final usedSecret = stream.apiSecret;
        if (usedSecret != null && usedSecret != apiSecret) {
          try {
            await repository.updateMaidCafeConfig(
              widget.server,
              daemonUrl: 'http://127.0.0.1:$resolvedPort',
              metricsSecret: usedSecret,
            );
          } catch (_) {
            // Best effort: keep the working connection regardless.
          }
        }
        return true;
      }
      return false;
    } catch (_) {
      // The shared session is broken; drop it so the next connect reopens.
      _sessionRegistry.invalidate(widget.server);
      rethrow;
    }
  }

  /// Opens the tabbed install sheet: channel → what the script does → the
  /// exact script. Returns the chosen channel name, or null when cancelled.
  Future<String?> _showInstallSheet({
    required MaidCafeDistributionTarget target,
    required bool updating,
    required int port,
    required String apiSecret,
  }) async {
    if (target.platform != 'linux') {
      throw StateError(
        'maidCafeUnsupportedPlatform'.tr(
          args: [target.platform, target.architecture],
        ),
      );
    }
    final channels = await fetchMaidCafeDistributionChannels();
    final installable = channels
        .where(
          (channel) =>
              channel.latest?.artifactFor(
                target.platform,
                target.architecture,
              ) !=
              null,
        )
        .toList();
    if (installable.isEmpty) {
      throw StateError(
        'maidCafeNoInstallableChannels'.tr(
          args: [target.platform, target.architecture],
        ),
      );
    }
    if (!mounted) return null;
    return showModalBottomSheet<String>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (sheetContext) => MaidCafeInstallSheet(
        channels: installable,
        updating: updating,
        transport: _transport,
        scriptBuilder: (channel) => _buildInstallPreviewScript(
          channel: channel,
          target: target,
          port: port,
          apiSecret: apiSecret,
        ),
      ),
    );
  }

  /// Builds the exact install script the flow will run for [channel], so the
  /// sheet can show it before anything touches the server.
  Future<String> _buildInstallPreviewScript({
    required String channel,
    required MaidCafeDistributionTarget target,
    required int port,
    required String apiSecret,
    bool updating = false,
  }) async {
    final artifact = await fetchMaidCafeDistributionArtifact(
      channel: channel,
      platform: target.platform,
      architecture: target.architecture,
    );
    return buildMaidCafeDaemonInstallScript(
      daemonId: _configText(_daemonIdController, 'maidkit-${widget.server.id}'),
      cloudUrl: _cloudUrlController.text.trim(),
      cloudSecret: _cloudSecretController.text,
      artifactUrl: artifact.downloadUrl,
      version: artifact.version,
      transport: _transport,
      listenHost: _configText(_listenHostController, '127.0.0.1'),
      port: port,
      apiSecret: apiSecret,
      metricsInterval: _configText(_metricsIntervalController, '1m'),
      logsInterval: _configText(_logsIntervalController, '30s'),
      requestTimeout: _configText(_requestTimeoutController, '10s'),
      scriptTimeout: _configText(_scriptTimeoutController, '30s'),
      slowOpTimeout: _configText(_slowOpTimeoutController, '30m'),
      maxBodyBytes: _configInt(_maxBodyBytesController, 65536),
      maxConcurrentRuns: _configInt(_maxConcurrentRunsController, 4),
      actions: List.unmodifiable(_actions),
      alarms: List.unmodifiable(_alarms),
      fileRoots: _fileRootsForSave,
      updateOnly: updating,
    );
  }

  Future<void> _install({bool updating = false}) async {
    if (_busy || !widget.connected) return;
    if (_portController.text.trim().isNotEmpty && _configuredPort() == null) {
      setState(() => _message = 'maidCafePortInvalid'.tr());
      return;
    }
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      // Updates replace only the daemon binary, so the live config is not
      // needed and must not be rewritten; keep the current port.
      final apiSecret =
          updating && _metricsSecretController.text.trim().isNotEmpty
          ? _metricsSecretController.text.trim()
          : generateMaidCafeApiSecret();
      final port = await _resolveMaidCafePort(refreshRemote: updating);
      if (!mounted) return;
      final manager = ref.read(connectionManagerProvider);
      final target = await detectMaidCafeDistributionTarget(
        manager: manager,
        serverId: widget.server.id,
      ).timeout(const Duration(seconds: 20));
      final channel = await _showInstallSheet(
        target: target,
        updating: updating,
        port: port,
        apiSecret: apiSecret,
      );
      if (channel == null) return;
      final existing = await detectMaidCafeInstallation(
        manager: manager,
        serverId: widget.server.id,
      ).timeout(const Duration(seconds: 20));
      if (!updating && !existing.contains('managed') && existing.isNotEmpty) {
        if (mounted) {
          setState(() {
            _state = _MaidCafeState.conflict;
            _message =
                '${'maidCafeExistingInstallation'.tr()}\n'
                '${existing.join('\n')}';
          });
        }
        return;
      }
      final credential = await ref
          .read(serverRepositoryProvider)
          .credentialFor(widget.server);
      final sudoPassword = credential.type == CredentialType.password
          ? credential.password
          : null;
      await installMaidCafeApplication(
        ref: ref,
        server: widget.server,
        channel: channel,
        sudoPassword: sudoPassword,
        port: port,
        apiSecret: apiSecret,
        daemonId: _configText(
          _daemonIdController,
          'maidkit-${widget.server.id}',
        ),
        cloudUrl: _cloudUrlController.text.trim(),
        cloudSecret: _cloudSecretController.text,
        transport: _transport,
        listenHost: _configText(_listenHostController, '127.0.0.1'),
        metricsInterval: _configText(_metricsIntervalController, '1m'),
        logsInterval: _configText(_logsIntervalController, '30s'),
        requestTimeout: _configText(_requestTimeoutController, '10s'),
        scriptTimeout: _configText(_scriptTimeoutController, '30s'),
        slowOpTimeout: _configText(_slowOpTimeoutController, '30m'),
        maxBodyBytes: _configInt(_maxBodyBytesController, 65536),
        maxConcurrentRuns: _configInt(_maxConcurrentRunsController, 4),
        actions: List.unmodifiable(_actions),
        alarms: List.unmodifiable(_alarms),
        fileRoots: _fileRootsForSave,
        updateOnly: updating,
        target: target,
      );
      await _cacheMaidCafePort(port);
      final opened = await _openStream(port: port, force: true);
      if (!opened) return;
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.running;
          _latestVersion = null;
          _message = 'maidCafeInstallApplicationSuccess'.tr();
        });
        Future<void>.microtask(_refreshMetrics);
      }
    } catch (error) {
      if (mounted) setState(() => _message = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _uninstall() async {
    if (_busy || !widget.connected || _state != _MaidCafeState.running) {
      return;
    }
    final approved = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text('maidCafeUninstallConfirmTitle'.tr()),
        content: Text('maidCafeUninstallConfirm'.tr()),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext, false),
            child: Text('commonCancel'.tr()),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialogContext, true),
            child: Text('maidCafeUninstall'.tr()),
          ),
        ],
      ),
    );
    if (approved != true || !mounted) return;
    _closeStream();
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      final sudoPassword = await _sudoPassword();
      await uninstallMaidCafeApplication(
        ref: ref,
        server: widget.server,
        sudoPassword: sudoPassword,
      );
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.notInstalled;
          _latestVersion = null;
          _message = 'maidCafeUninstallSuccess'.tr();
        });
      }
    } catch (error) {
      if (mounted) setState(() => _message = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _showDaemonLogs() async {
    if (!mounted || !widget.connected || _busy) return;
    final manager = ref.read(connectionManagerProvider);
    final credential = await ref
        .read(serverRepositoryProvider)
        .credentialFor(widget.server);
    final sudoPassword = credential.type == CredentialType.password
        ? credential.password
        : null;
    if (!mounted) return;
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (sheetContext) => _MaidCafeLogsSheet(
        title: 'maidCafeDaemonLogs'.tr(),
        load: () => manager.getSystemdUnitLogs(
          widget.server.id,
          unit: 'maidcafe-daemon.service',
          lines: 200,
          sshUserIsRoot: widget.server.username == 'root',
          sudoPassword: sudoPassword,
        ),
      ),
    );
  }

  Future<void> _rotateApiSecret() async {
    if (_busy || _stream == null || _state != _MaidCafeState.running) return;
    final apiSecret = generateMaidCafeApiSecret();
    _metricsSecretController.text = apiSecret;
    setState(() {
      _busy = true;
      _message = null;
      _stream = null;
    });
    _sessionRegistry.invalidate(widget.server);
    try {
      final credential = await ref
          .read(serverRepositoryProvider)
          .credentialFor(widget.server);
      final sudoPassword = credential.type == CredentialType.password
          ? credential.password
          : null;
      final port = await _resolveMaidCafePort();
      final manager = ref.read(connectionManagerProvider);
      await runWithDeployTerminal(
        ref: ref,
        title: 'maidCafeRotateApiSecret'.tr(),
        subtitle: widget.server.name,
        command: 'write MaidCafe API secret · restart systemd service',
        run: (onOutput) => manager.runPrivilegedScriptSnippet(
          widget.server.id,
          script: buildMaidCafeDaemonConfigScript(
            currentConfig: _serverConfigText,
            daemonId: _configText(
              _daemonIdController,
              'maidkit-${widget.server.id}',
            ),
            cloudUrl: _cloudUrlController.text.trim(),
            cloudSecret: _cloudSecretController.text,
            apiSecret: apiSecret,
            port: port,
            transport: _transport,
            listenHost: _configText(_listenHostController, '127.0.0.1'),
            metricsInterval: _configText(_metricsIntervalController, '1m'),
            logsInterval: _configText(_logsIntervalController, '30s'),
            requestTimeout: _configText(_requestTimeoutController, '10s'),
            scriptTimeout: _configText(_scriptTimeoutController, '30s'),
            slowOpTimeout: _configText(_slowOpTimeoutController, '30m'),
            maxBodyBytes: _configInt(_maxBodyBytesController, 65536),
            maxConcurrentRuns: _configInt(_maxConcurrentRunsController, 4),
            terminalEnabled: _terminalEnabledKnown ? _terminalEnabled : null,
            terminalSecret: _terminalSecretController.text.trim(),
            terminalAllowedOrigins: _terminalOrigins,
            terminalUsers: _terminalUsers,
            terminalRelayEnabled: _terminalRelayEnabledKnown
                ? _terminalRelayEnabled
                : null,
            actions: List.unmodifiable(_actions),
            alarms: List.unmodifiable(_alarms),
          ),
          onOutput: onOutput,
          sshUserIsRoot: widget.server.username == 'root',
          sudoPassword: sudoPassword,
        ),
      );
      await ref
          .read(serverRepositoryProvider)
          .updateMaidCafeConfig(
            widget.server,
            daemonUrl: 'http://127.0.0.1:$port',
            metricsSecret: apiSecret,
          );
      final opened = await _openStream(port: port, force: true);
      if (!opened) return;
      try {
        await _loadDaemonConfig();
      } catch (_) {
        // Keep the working session even if the read-back is transiently busy.
      }
      if (mounted) {
        setState(() => _message = 'maidCafeRotateApiSecretSuccess'.tr());
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.unavailable;
          _message = error.toString();
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// Mirrors the relay switch onto the cloud's daemon record.
  ///
  /// The cloud refuses to mint a relayed session while that record has not
  /// opted in, so writing only the daemon's configuration would leave the
  /// relay broken with a bare "forbidden". A failure here is reported but does
  /// not undo the configuration that is already deployed.
  Future<void> _syncRelayOptIn() async {
    if (!_terminalRelayEnabledKnown) return;
    final daemonId = widget.server.maidCafeDaemonId?.trim();
    if (daemonId == null || daemonId.isEmpty) return;
    try {
      await ref
          .read(maidCafeServiceProvider)
          .updateDaemon(daemonId, terminalRelayEnabled: _terminalRelayEnabled);
    } catch (error) {
      if (mounted) {
        setState(
          () => _message = 'maidCafeTerminalRelayOptInFailed'.tr(
            args: [error.toString()],
          ),
        );
      }
    }
  }

  Future<void> _syncConfiguration({String? successMessage}) async {
    if (_busy || _stream == null || _state != _MaidCafeState.running) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    final stream = _stream;
    final apiSecret = _metricsSecretController.text.trim().isEmpty
        ? stream?.apiSecret ?? generateMaidCafeApiSecret()
        : _metricsSecretController.text.trim();
    _stream = null;
    _sessionRegistry.invalidate(widget.server);
    try {
      final credential = await ref
          .read(serverRepositoryProvider)
          .credentialFor(widget.server);
      final sudoPassword = credential.type == CredentialType.password
          ? credential.password
          : null;
      final port = await _resolveMaidCafePort();
      final manager = ref.read(connectionManagerProvider);
      await runWithDeployTerminal(
        ref: ref,
        title: 'maidCafeSaveConfiguration'.tr(),
        subtitle: widget.server.name,
        command: 'write MaidCafe configuration · restart systemd service',
        run: (onOutput) => manager.runPrivilegedScriptSnippet(
          widget.server.id,
          script: buildMaidCafeDaemonConfigScript(
            currentConfig: _serverConfigText,
            daemonId: _configText(
              _daemonIdController,
              'maidkit-${widget.server.id}',
            ),
            cloudUrl: _cloudUrlController.text.trim(),
            cloudSecret: _cloudSecretController.text,
            apiSecret: apiSecret,
            port: port,
            transport: _transport,
            listenHost: _configText(_listenHostController, '127.0.0.1'),
            metricsInterval: _configText(_metricsIntervalController, '1m'),
            logsInterval: _configText(_logsIntervalController, '30s'),
            requestTimeout: _configText(_requestTimeoutController, '10s'),
            scriptTimeout: _configText(_scriptTimeoutController, '30s'),
            slowOpTimeout: _configText(_slowOpTimeoutController, '30m'),
            maxBodyBytes: _configInt(_maxBodyBytesController, 65536),
            maxConcurrentRuns: _configInt(_maxConcurrentRunsController, 4),
            terminalEnabled: _terminalEnabledKnown ? _terminalEnabled : null,
            terminalSecret: _terminalSecretController.text.trim(),
            terminalAllowedOrigins: _terminalOrigins,
            terminalUsers: _terminalUsers,
            terminalRelayEnabled: _terminalRelayEnabledKnown
                ? _terminalRelayEnabled
                : null,
            actions: List.unmodifiable(_actions),
            alarms: List.unmodifiable(_alarms),
            fileRoots: _fileRootsForSave,
          ),
          onOutput: onOutput,
          sshUserIsRoot: widget.server.username == 'root',
          sudoPassword: sudoPassword,
        ),
      );
      await _cacheMaidCafePort(port);
      await ref
          .read(serverRepositoryProvider)
          .updateMaidCafeConfig(
            widget.server,
            daemonUrl: 'http://127.0.0.1:$port',
            metricsSecret: apiSecret,
          );
      // The check reads this to tell a closed port from a terminal that is
      // switched off; only claim it when this editor wrote the switch.
      if (_terminalEnabledKnown) {
        await ref
            .read(serverRepositoryProvider)
            .setMaidCafeTerminalEnabled(widget.server, _terminalEnabled);
      }
      // What the editor just wrote is the allowlist a session may open as, so
      // the picker offers exactly the accounts this save left behind.
      await ref
          .read(serverRepositoryProvider)
          .setMaidCafeTerminalUsers(widget.server, _terminalUsers);
      await _syncRelayOptIn();
      // The config and scripts are on the server; the reopen failure below is
      // connection-only, so the local snapshot is already committed.
      _savedActions = List.unmodifiable(_actions);
      _savedFileRoots = _fileRoots;
      final opened = await _openStream(port: port, force: true);
      if (!opened) return;
      try {
        await _loadDaemonConfig();
      } catch (_) {
        // The run already succeeded; a read-back failure must not mark the
        // daemon unavailable or leave the editor with stale raw text.
      }
      if (mounted) {
        setState(
          () => _message =
              successMessage ?? 'maidCafeSaveConfigurationSuccess'.tr(),
        );
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.unavailable;
          _message = error.toString();
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _checkForUpdate() async {
    if (_busy || !widget.connected || _stream == null) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      final manager = ref.read(connectionManagerProvider);
      final target = await detectMaidCafeDistributionTarget(
        manager: manager,
        serverId: widget.server.id,
      ).timeout(const Duration(seconds: 20));
      final latest = await fetchMaidCafeLatestVersion(
        platform: target.platform,
        architecture: target.architecture,
      );
      final current = _stream?.version;
      if (mounted) {
        setState(() {
          _latestVersion = latest == current ? null : latest;
          _message = latest == current
              ? 'maidCafeUpToDate'.tr()
              : 'maidCafeUpdateAvailable'.tr(args: [latest]);
        });
      }
    } catch (error) {
      if (mounted) setState(() => _message = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _refreshMetrics({bool reloadPanels = false}) async {
    final stream = _stream;
    if (stream == null || _busy) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      await stream.metrics();
      if (mounted) {
        setState(() {
          _streamVersion = _streamVersionLabel(stream);
          if (reloadPanels) _metricsRefreshTrigger++;
        });
      }
    } catch (error) {
      Object messageError = error;
      if (identical(_stream, stream)) {
        _stream = null;
        _sessionRegistry.invalidate(widget.server);
        try {
          await _openStream(force: true);
        } catch (reconnectError) {
          messageError = reconnectError;
        }
      }
      if (mounted) setState(() => _message = messageError.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _sendTestNotification() async {
    final stream = _stream;
    if (stream == null || _busy) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    try {
      await stream.sendTestNotification();
      if (mounted) {
        setState(() => _message = 'maidCafeTestNotificationSent'.tr());
      }
    } catch (error) {
      if (mounted) setState(() => _message = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// Distinct action names present in the loaded audit entries, sorted.
  List<String> get _auditEntryNames {
    final names = <String>{for (final entry in _auditEntries) entry.name};
    final sorted = names.toList()..sort();
    return sorted;
  }

  /// Audit entries narrowed to the selected action (all when no filter).
  List<MaidCafeAuditEntry> get _visibleAuditEntries {
    final filter = _auditFilter;
    if (filter == null) return _auditEntries;
    return [
      for (final entry in _auditEntries)
        if (entry.name == filter) entry,
    ];
  }

  Future<void> _loadAudit() async {
    final stream = _stream;
    if (stream == null || _busy || _auditLoading) return;
    setState(() {
      _auditLoading = true;
      _auditError = null;
    });
    try {
      final entries = await stream.audit();
      if (mounted) {
        setState(() {
          _auditEntries = entries;
          _auditLoaded = true;
        });
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          // Terminal: do not reschedule on failure either, or the page
          // flashes the loader forever against an old daemon. The refresh
          // button retries.
          _auditLoaded = true;
          _auditError = error.toString();
        });
      }
    } finally {
      if (mounted) setState(() => _auditLoading = false);
    }
  }

  /// Opens the full captured log for one audit entry.
  void _showAuditLog(BuildContext context, MaidCafeAuditEntry entry) {
    showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (sheetContext) => _MaidCafeAuditLogSheet(entry: entry),
    );
  }

  Future<void> _confirmClearAudit() async {
    final stream = _stream;
    if (stream == null || _busy) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text('maidCafeAuditClearConfirmTitle'.tr()),
        content: Text('maidCafeAuditClearConfirm'.tr()),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext, false),
            child: Text('maidCafeCancel'.tr()),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialogContext, true),
            child: Text('maidCafeAuditClear'.tr()),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    setState(() => _busy = true);
    try {
      await stream.clearAudit();
      if (mounted) {
        setState(() {
          _auditEntries = const [];
          _auditError = null;
          _auditFilter = null;
        });
      }
    } catch (error) {
      if (mounted) setState(() => _auditError = error.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _invokeAction(MaidCafeActionDefinition action) async {
    final stream = _stream;
    if (stream == null || _busy) return;
    final variables = maidCafeActionTemplateVariables(action.script);
    Map<String, dynamic>? body;
    if (variables.isNotEmpty) {
      body = await _promptActionVariables(action, variables);
      if (body == null || !mounted) return; // Cancelled.
    }
    setState(() {
      _busy = true;
      _runningActionName = action.name;
    });
    try {
      final result = await stream.invokeAction(
        action.name,
        body: body,
        invokedBy: ref.read(cloudUserProvider).asData?.value?.handle,
      );
      if (mounted) {
        setState(() => _actionResults[action.name] = result);
      }
    } catch (error) {
      if (mounted) setState(() => _message = error.toString());
    } finally {
      if (mounted) {
        setState(() {
          _busy = false;
          _runningActionName = null;
        });
      }
      await _loadAudit();
    }
  }

  /// Collects values for the `{{ name }}` template variables [action.script]
  /// references. Returns the JSON body for the invocation, or null when the
  /// user cancels. Previous values are prefilled.
  Future<Map<String, String>?> _promptActionVariables(
    MaidCafeActionDefinition action,
    List<String> variables,
  ) async {
    final previous = _actionVariableValues[action.name] ?? const {};
    final controllers = <String, TextEditingController>{
      for (final variable in variables)
        variable: TextEditingController(text: previous[variable] ?? ''),
    };
    final values = await showDialog<Map<String, String>>(
      context: context,
      builder: (dialogContext) => AlertDialog(
        title: Text('maidCafeActionVariables'.tr()),
        content: SizedBox(
          width: 420,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text('maidCafeActionVariablesHint'.tr()),
                for (final variable in variables) ...[
                  const SizedBox(height: 12),
                  TextField(
                    controller: controllers[variable],
                    autofocus: variable == variables.first,
                    decoration: InputDecoration(
                      labelText: variable,
                      border: const OutlineInputBorder(),
                    ),
                    onSubmitted: variable == variables.last
                        ? (_) => Navigator.pop(dialogContext, {
                            for (final entry in controllers.entries)
                              entry.key: entry.value.text,
                          })
                        : null,
                  ),
                ],
              ],
            ),
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogContext),
            child: Text('maidCafeCancel'.tr()),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(dialogContext, {
              for (final entry in controllers.entries)
                entry.key: entry.value.text,
            }),
            child: Text('maidCafeRunAction'.tr()),
          ),
        ],
      ),
    );
    for (final controller in controllers.values) {
      controller.dispose();
    }
    if (values != null) {
      _actionVariableValues[action.name] = values;
    }
    return values;
  }

  @override
  Widget build(BuildContext context) {
    super.build(context);
    return widget.mode == MaidCafeTabMode.payload
        ? _buildPayload(context)
        : _buildInstallation(context);
  }

  Widget _buildInstallation(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final bodyKey = !widget.connected ? 'disconnected' : _state.name;
    return SingleChildScrollView(
      padding: const EdgeInsets.all(MaidKitSpace.xl),
      child: Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 1120),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  Container(
                    width: 36,
                    height: 36,
                    decoration: BoxDecoration(
                      color: scheme.primaryContainer.withValues(alpha: 0.45),
                      borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                    ),
                    child: Icon(
                      Symbols.local_cafe,
                      size: 20,
                      color: scheme.primary,
                    ),
                  ),
                  const SizedBox(width: MaidKitSpace.md),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          'maidCafeTitle'.tr(),
                          style: theme.textTheme.titleMedium?.copyWith(
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        if (_streamVersion != null)
                          Text(
                            _streamVersion!,
                            style: theme.textTheme.bodySmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                      ],
                    ),
                  ),
                  // Only a live stream is worth a check: this header also
                  // covers hosts where no daemon has answered yet.
                  AnimatedSwitcher(
                    duration: const Duration(milliseconds: 220),
                    child: _stream != null
                        ? Icon(
                            Symbols.check_circle,
                            key: const ValueKey('live'),
                            size: 20,
                            color: scheme.primary,
                          )
                        : const SizedBox.shrink(key: ValueKey('idle')),
                  ),
                ],
              ),
              const SizedBox(height: MaidKitSpace.lg),
              AnimatedSwitcher(
                duration: const Duration(milliseconds: 240),
                switchInCurve: Curves.easeOutCubic,
                switchOutCurve: Curves.easeInCubic,
                child: KeyedSubtree(
                  key: ValueKey(bodyKey),
                  child: !widget.connected
                      ? _connectionPrompt()
                      : _state == _MaidCafeState.checking
                      ? _checkingPrompt()
                      : _state == _MaidCafeState.conflict
                      ? _conflictPrompt()
                      : _state == _MaidCafeState.notInstalled
                      ? _notInstalledPrompt(context)
                      : _state == _MaidCafeState.unavailable
                      ? _unavailablePrompt(context)
                      : Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            // The daemon's own overview of how the host is
                            // doing, before the operations that act on it.
                            if (_stream != null) ...[
                              MaidCafeHealthSection(
                                session: _stream!,
                                refreshTrigger: _metricsRefreshTrigger,
                              ),
                              const SizedBox(height: MaidKitSpace.md),
                              MaidCafeMetricsHistorySection(
                                session: _stream!,
                                refreshTrigger: _metricsRefreshTrigger,
                              ),
                              const SizedBox(height: MaidKitSpace.sm),
                            ],
                            _installationRunning(),
                          ],
                        ),
                ),
              ),
              if (_message != null) ...[
                const SizedBox(height: MaidKitSpace.lg),
                _messageBanner(context),
              ],
            ],
          ),
        ),
      ),
    );
  }

  Widget _messageBanner(BuildContext context) {
    final message = _message;
    if (message == null) return const SizedBox.shrink();
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final looksLikeError =
        message.contains('Exception') ||
        message.contains('Error') ||
        _state == _MaidCafeState.unavailable ||
        _state == _MaidCafeState.conflict;
    final accent = looksLikeError ? scheme.error : scheme.onSurfaceVariant;
    return MaidKitTonalSurface(
      color: looksLikeError
          ? scheme.errorContainer.withValues(alpha: 0.35)
          : null,
      borderRadius: BorderRadius.circular(MaidKitRadius.md),
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.md,
        MaidKitSpace.sm,
        MaidKitSpace.xs,
        MaidKitSpace.sm,
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          Icon(
            looksLikeError ? Symbols.error_outline : Symbols.info,
            size: 18,
            color: accent,
          ),
          const SizedBox(width: MaidKitSpace.sm),
          Expanded(
            child: SelectableText(
              message,
              style: theme.textTheme.bodySmall?.copyWith(
                color: looksLikeError
                    ? scheme.onErrorContainer
                    : scheme.onSurface,
              ),
            ),
          ),
          IconButton(
            tooltip: 'commonClose'.tr(),
            visualDensity: VisualDensity.compact,
            iconSize: 16,
            onPressed: () => setState(() => _message = null),
            icon: const Icon(Symbols.close),
          ),
        ],
      ),
    );
  }

  Widget _buildPayload(BuildContext context) {
    final running = widget.connected && _state == _MaidCafeState.running;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: running
              ? _payloadTabs(context)
              : SingleChildScrollView(
                  padding: const EdgeInsets.all(MaidKitSpace.xl),
                  child: !widget.connected
                      ? _connectionPrompt()
                      : _state == _MaidCafeState.checking
                      ? _checkingPrompt()
                      : _state == _MaidCafeState.conflict
                      ? _conflictPrompt()
                      : _state == _MaidCafeState.unavailable
                      ? _unavailablePrompt(context)
                      : _notInstalledPrompt(context),
                ),
        ),
        if (_message != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.lg,
              MaidKitSpace.sm,
              MaidKitSpace.lg,
              MaidKitSpace.md,
            ),
            child: _messageBanner(context),
          ),
      ],
    );
  }

  Widget _payloadTabs(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return DefaultTabController(
      length: 6,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(
              MaidKitSpace.xl,
              MaidKitSpace.lg,
              MaidKitSpace.md,
              MaidKitSpace.xs,
            ),
            child: Row(
              children: [
                Container(
                  width: 32,
                  height: 32,
                  decoration: BoxDecoration(
                    color: scheme.primaryContainer.withValues(alpha: 0.45),
                    borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                  ),
                  child: Icon(Symbols.tune, size: 18, color: scheme.primary),
                ),
                const SizedBox(width: MaidKitSpace.md),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'maidCafeOpenPayloadTab'.tr(),
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      Text(
                        [widget.server.name, ?_streamVersion].join(' · '),
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(
                          color: scheme.onSurfaceVariant,
                        ),
                      ),
                    ],
                  ),
                ),
                IconButton(
                  tooltip: 'maidCafeViewDaemonLogs'.tr(),
                  onPressed: _busy ? null : _showDaemonLogs,
                  icon: const Icon(Symbols.article, size: 20),
                ),
              ],
            ),
          ),
          TabBar(
            isScrollable: true,
            tabAlignment: TabAlignment.start,
            padding: const EdgeInsets.symmetric(horizontal: MaidKitSpace.md),
            dividerColor: scheme.outlineVariant.withValues(alpha: 0.35),
            tabs: [
              IconLabelTab(
                icon: const Icon(Symbols.settings, size: 18),
                label: 'maidCafeConfigTab'.tr(),
              ),
              IconLabelTab(
                icon: const Icon(Symbols.inventory_2, size: 18),
                label: 'maidCafeContainersTab'.tr(),
              ),
              IconLabelTab(
                icon: const Icon(Symbols.speed, size: 18),
                label: 'maidCafeAlarms'.tr(),
              ),
              IconLabelTab(
                icon: const Icon(Symbols.play_arrow, size: 18),
                label: 'maidCafeActions'.tr(),
              ),
              IconLabelTab(
                icon: const Icon(Symbols.folder_open, size: 18),
                label: 'maidCafeFilesTab'.tr(),
              ),
              IconLabelTab(
                icon: const Icon(Symbols.receipt_long, size: 18),
                label: 'maidCafeAuditTab'.tr(),
              ),
            ],
          ),
          Expanded(
            child: TabBarView(
              children: [
                _configEditor(context),
                _uploadsTab(context),
                _alarmsTab(context),
                _actionsTab(context),
                _filesTab(context),
                _auditTab(context),
              ],
            ),
          ),
        ],
      ),
    );
  }

  /// Quiet tonal footer shared by tabs that commit configuration back to the
  /// host daemon.
  Widget _stickyFooter(
    BuildContext context, {
    required Widget leading,
    required List<Widget> actions,
  }) {
    final scheme = Theme.of(context).colorScheme;
    return Material(
      color: scheme.surfaceContainer.withValues(alpha: 0.7),
      surfaceTintColor: Colors.transparent,
      child: Padding(
        padding: const EdgeInsets.symmetric(
          horizontal: MaidKitSpace.lg,
          vertical: MaidKitSpace.sm,
        ),
        child: Row(
          children: [
            Expanded(child: leading),
            const SizedBox(width: MaidKitSpace.md),
            ...actions,
          ],
        ),
      ),
    );
  }

  Widget _uploadsTab(BuildContext context) {
    final stream = _stream;
    if (stream == null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(32),
          child: Text(
            'maidCafeUploadsNeedSession'.tr(),
            textAlign: TextAlign.center,
          ),
        ),
      );
    }
    return MaidCafeUploadsTab(session: stream, onPersist: _persistUploadsPatch);
  }

  /// Persists managed-upload settings by patching the root-owned config over
  /// SSH — the daemon user cannot write /etc/maidcafe/config.toml on
  /// MaidKit-managed hosts — and letting the daemon's config watcher
  /// hot-reload it.
  Future<void> _persistUploadsPatch(Map<String, Object?> patch) async {
    final credential = await ref
        .read(serverRepositoryProvider)
        .credentialFor(widget.server);
    final sudoPassword = credential.type == CredentialType.password
        ? credential.password
        : null;
    final manager = ref.read(connectionManagerProvider);
    final stdio = _transport == 'stdio';
    await runWithDeployTerminal(
      ref: ref,
      title: 'maidCafeContainersTab'.tr(),
      subtitle: widget.server.name,
      command: 'write upload settings',
      run: (onOutput) => manager.runPrivilegedScriptSnippet(
        widget.server.id,
        script:
            buildMaidCafeUploadsPatchScript(
              currentConfig: _serverConfigText,
              values: maidCafeUploadsPatchTomlValues(patch),
              stdio: stdio,
            ) +
            (stdio
                ? ''
                : '\nsystemctl reload maidcafe-daemon 2>/dev/null || true\n'),
        onOutput: onOutput,
        sshUserIsRoot: widget.server.username == 'root',
        sudoPassword: sudoPassword,
      ),
    );
    _serverConfigText = patchMaidCafeConfigText(
      _serverConfigText,
      maidCafeUploadsPatchTomlValues(patch),
    );
    _daemonConfig = MaidCafeDaemonConfig.parse(_serverConfigText);
    if (mounted) setState(() {});
  }

  Widget _actionsTab(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.all(MaidKitSpace.lg),
            children: [
              Row(
                children: [
                  Expanded(
                    child: MaidKitSectionLabel(
                      'maidCafeActions'.tr(),
                      padding: EdgeInsets.zero,
                    ),
                  ),
                  Wrap(
                    spacing: MaidKitSpace.sm,
                    runSpacing: MaidKitSpace.sm,
                    children: [
                      OutlinedButton.icon(
                        onPressed: _busy ? null : _sendTestNotification,
                        icon: const Icon(
                          Symbols.notifications_active,
                          size: 18,
                        ),
                        label: Text('maidCafeSendTestNotification'.tr()),
                      ),
                      FilledButton.tonalIcon(
                        onPressed: _busy
                            ? null
                            : () => setState(
                                () => _showComposer = !_showComposer,
                              ),
                        icon: Icon(
                          _showComposer ? Symbols.close : Symbols.add,
                          size: 18,
                        ),
                        label: Text(
                          _showComposer
                              ? 'maidCafeCancel'.tr()
                              : 'maidCafeAddAction'.tr(),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
              if (_showComposer) ...[
                const SizedBox(height: MaidKitSpace.md),
                _actionComposer(context),
              ],
              // Stable gap between the composer block and the list: when the
              // composer closes after an add, the first card keeps the same
              // 16px breathing room instead of abutting the header.
              const SizedBox(height: MaidKitSpace.lg),
              if (_actions.isEmpty && !_showComposer)
                MaidKitTonalSurface(
                  child: MaidKitEmptyState(
                    compact: true,
                    icon: Symbols.play_arrow,
                    title: 'maidCafeNoActions'.tr(),
                  ),
                ),
              for (final action in _actions) ...[
                _MaidCafeActionCard(
                  key: ValueKey('maidcafe-action-${action.name}'),
                  action: action,
                  busy: _busy,
                  running: _runningActionName == action.name,
                  result: _actionResults[action.name],
                  onChanged: _stageAction,
                  onRun: () => _invokeAction(action),
                  onDelete: () => _removeAction(action),
                ),
                const SizedBox(height: MaidKitSpace.md),
              ],
            ],
          ),
        ),
        _actionsFooter(context),
      ],
    );
  }

  /// The directories the daemon's file API serves.
  ///
  /// This is what makes a browser able to manage files without SSH, and the
  /// reason a root can be marked privileged: writes there go through the
  /// `maidkit-priv` helper as root, which is how a web client edits an nginx or
  /// Caddy configuration. The editor writes both allowlists at once — the
  /// daemon's roots and the helper's profiles — so they cannot drift apart.
  Widget _filesTab(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final roots = _fileRoots;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.all(MaidKitSpace.lg),
            children: [
              Row(
                children: [
                  Expanded(
                    child: MaidKitSectionLabel(
                      'maidCafeFilesTab'.tr(),
                      padding: EdgeInsets.zero,
                    ),
                  ),
                  if (roots != null)
                    FilledButton.tonalIcon(
                      onPressed: _busy
                          ? null
                          : () => setState(
                              () => _showRootComposer = !_showRootComposer,
                            ),
                      icon: Icon(
                        _showRootComposer ? Symbols.close : Symbols.add,
                        size: 18,
                      ),
                      label: Text(
                        _showRootComposer
                            ? 'maidCafeCancel'.tr()
                            : 'maidCafeAddRoot'.tr(),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: MaidKitSpace.xs),
              Text(
                'maidCafeFilesHint'.tr(),
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: MaidKitSpace.md),
              if (roots == null)
                MaidKitTonalSurface(
                  child: MaidKitEmptyState(
                    compact: true,
                    icon: Symbols.folder_off,
                    title: 'maidCafeFilesUnread'.tr(),
                  ),
                )
              else ...[
                if (_showRootComposer) ...[
                  _rootComposer(context),
                  const SizedBox(height: MaidKitSpace.lg),
                ],
                if (roots.isEmpty && !_showRootComposer)
                  MaidKitTonalSurface(
                    child: MaidKitEmptyState(
                      compact: true,
                      icon: Symbols.folder_open,
                      title: 'maidCafeNoRoots'.tr(),
                    ),
                  ),
                for (var i = 0; i < roots.length; i++) ...[
                  _MaidCafeRootCard(
                    key: ValueKey('maidcafe-root-${roots[i].path}-$i'),
                    root: roots[i],
                    busy: _busy,
                    onChanged: (root) => _stageFileRoot(i, root),
                    onDelete: () => _removeFileRoot(i),
                  ),
                  const SizedBox(height: MaidKitSpace.md),
                ],
              ],
            ],
          ),
        ),
        _filesFooter(context),
      ],
    );
  }

  Widget _filesFooter(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final dirty = _fileRootsDirty;
    return _stickyFooter(
      context,
      leading: Row(
        children: [
          if (dirty) ...[
            Icon(Symbols.circle, size: 8, color: scheme.primary),
            const SizedBox(width: MaidKitSpace.sm),
          ],
          Expanded(
            child: Text(
              dirty
                  ? 'maidCafeUnsavedChanges'.tr()
                  : 'maidCafeAllChangesSaved'.tr(),
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          ),
        ],
      ),
      actions: [
        if (dirty) ...[
          OutlinedButton(
            onPressed: _busy ? null : _discardFileRootChanges,
            child: Text('maidCafeDiscardChanges'.tr()),
          ),
          const SizedBox(width: MaidKitSpace.sm),
        ],
        FilledButton.icon(
          onPressed: dirty && !_busy
              ? () => _syncConfiguration(
                  successMessage: 'maidCafeSaveRootsSuccess'.tr(),
                )
              : null,
          icon: const Icon(Symbols.save, size: 18),
          label: Text('maidCafeSaveActions'.tr()),
        ),
      ],
    );
  }

  Widget _rootComposer(BuildContext context) => _MaidCafeRootCard(
    key: const ValueKey('maidcafe-root-composer'),
    root: const MaidCafeFileRoot(path: ''),
    busy: _busy,
    composer: true,
    onChanged: (_) {},
    onSubmit: _addFileRoot,
    onDelete: () => setState(() => _showRootComposer = false),
  );

  Widget _auditTab(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    if (_stream != null && !_auditLoaded && !_auditLoading) {
      Future<void>.microtask(_loadAudit);
    }
    return ListView(
      padding: const EdgeInsets.all(MaidKitSpace.lg),
      children: [
        Row(
          children: [
            Expanded(
              child: MaidKitSectionLabel(
                'maidCafeAuditTitle'.tr(),
                padding: EdgeInsets.zero,
              ),
            ),
            if (_auditEntries.isNotEmpty)
              DropdownButtonHideUnderline(
                child: DropdownButton<String?>(
                  value: _auditFilter,
                  isDense: true,
                  hint: Text('maidCafeAuditFilter'.tr()),
                  items: [
                    DropdownMenuItem<String?>(
                      value: null,
                      child: Text('maidCafeAuditAll'.tr()),
                    ),
                    for (final name in _auditEntryNames)
                      DropdownMenuItem<String?>(value: name, child: Text(name)),
                  ],
                  onChanged: _busy
                      ? null
                      : (value) => setState(() => _auditFilter = value),
                ),
              ),
            IconButton(
              tooltip: 'maidCafeAuditClear'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: _busy || _auditEntries.isEmpty
                  ? null
                  : _confirmClearAudit,
              icon: const Icon(Symbols.delete_outline, size: 20),
            ),
            IconButton(
              tooltip: 'commonRefresh'.tr(),
              visualDensity: VisualDensity.compact,
              onPressed: _busy ? null : _loadAudit,
              icon: const Icon(Symbols.refresh, size: 20),
            ),
          ],
        ),
        const SizedBox(height: MaidKitSpace.md),
        if (_auditLoading)
          const _AuditLoading()
        else if (_auditError != null)
          MaidKitTonalSurface(
            child: MaidKitEmptyState(
              compact: true,
              icon: Symbols.error_outline,
              iconColor: scheme.error,
              title: 'maidCafeAuditTitle'.tr(),
              description: _auditError!,
            ),
          )
        else if (_auditEntries.isEmpty)
          MaidKitTonalSurface(
            child: MaidKitEmptyState(
              compact: true,
              icon: Symbols.receipt_long,
              title: 'maidCafeAuditEmpty'.tr(),
            ),
          )
        else if (_visibleAuditEntries.isEmpty)
          MaidKitTonalSurface(
            child: MaidKitEmptyState(
              compact: true,
              icon: Symbols.filter_alt_off,
              title: 'maidCafeAuditNoMatches'.tr(),
            ),
          )
        else
          MaidKitSegmentedList(
            children: [
              for (final entry in _visibleAuditEntries)
                _MaidCafeAuditRow(
                  entry: entry,
                  onTap: () => _showAuditLog(context, entry),
                ),
            ],
          ),
      ],
    );
  }

  Widget _actionComposer(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return MaidKitTonalSurface(
      borderRadius: BorderRadius.circular(MaidKitRadius.md),
      child: Padding(
        padding: MaidKitInsets.card,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _newActionNameController,
                    enabled: !_busy,
                    decoration: InputDecoration(
                      labelText: 'maidCafeActionSlug'.tr(),
                      hintText: 'deploy-web',
                    ),
                  ),
                ),
                const SizedBox(width: 12),
                Expanded(
                  child: TextField(
                    controller: _newActionDisplayNameController,
                    enabled: !_busy,
                    decoration: InputDecoration(
                      labelText: 'maidCafeActionDisplayName'.tr(),
                      hintText: 'Deploy the web app',
                    ),
                  ),
                ),
                const SizedBox(width: 12),
                FilledButton.icon(
                  onPressed: _busy ? null : _addAction,
                  icon: const Icon(Symbols.add),
                  label: Text('maidCafeAddAction'.tr()),
                ),
              ],
            ),
            const SizedBox(height: 12),
            _MaidCafeScriptField(
              controller: _newActionController,
              focusNode: _newActionFocusNode,
              onChanged: (_) {},
            ),
            const SizedBox(height: 6),
            Text(
              'maidCafeActionScriptHint'.tr(),
              style: Theme.of(context).textTheme.bodySmall
                  ?.copyWith(color: scheme.onSurfaceVariant),
            ),
            const SizedBox(height: 16),
            _MaidCafeExecutionSection(
              cwdController: _newActionCwdController,
              userController: _newActionUserController,
              timeoutController: _newActionTimeoutController,
              environment: _newActionEnvironment,
              enabled: !_busy,
              onEnvironmentChanged: (environment) =>
                  setState(() => _newActionEnvironment = environment),
            ),
          ],
        ),
      ),
    );
  }

  Widget _actionsFooter(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final dirty = _actionsDirty;
    return _stickyFooter(
      context,
      leading: Row(
        children: [
          if (dirty) ...[
            Icon(Symbols.circle, size: 8, color: scheme.primary),
            const SizedBox(width: MaidKitSpace.sm),
          ],
          Expanded(
            child: Text(
              dirty
                  ? 'maidCafeUnsavedChanges'.tr()
                  : 'maidCafeAllChangesSaved'.tr(),
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          ),
        ],
      ),
      actions: [
        if (dirty) ...[
          OutlinedButton(
            onPressed: _busy ? null : _discardActionChanges,
            child: Text('maidCafeDiscardChanges'.tr()),
          ),
          const SizedBox(width: MaidKitSpace.sm),
        ],
        FilledButton.icon(
          onPressed: dirty && !_busy
              ? () => _syncConfiguration(
                  successMessage: 'maidCafeSaveActionsSuccess'.tr(),
                )
              : null,
          icon: const Icon(Symbols.save, size: 18),
          label: Text('maidCafeSaveActions'.tr()),
        ),
      ],
    );
  }

  Widget _connectionPrompt() => MaidKitTonalSurface(
    padding: MaidKitInsets.card,
    child: MaidKitEmptyState(
      compact: true,
      icon: Symbols.link_off,
      title: 'maidCafeTitle'.tr(),
      description: widget.connectionError ?? 'detailConnectToCollect'.tr(),
      action: FilledButton.icon(
        onPressed: widget.onConnect,
        icon: const Icon(Symbols.link),
        label: Text('detailConnectForMetrics'.tr()),
      ),
    ),
  );

  Widget _checkingPrompt() => Skeletonizer(
    enabled: true,
    child: MaidKitTonalSurface(
      padding: MaidKitInsets.card,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              const Icon(Symbols.local_cafe),
              const SizedBox(width: 10),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('maidCafeTitle'.tr()),
                    Text('maidCafeInstallChecking'.tr()),
                  ],
                ),
              ),
              const Icon(Symbols.sync),
            ],
          ),
          const SizedBox(height: 20),
          const Text('Checking installation and opening a secure session'),
          const SizedBox(height: 10),
          const Text('Loading daemon configuration and metrics'),
        ],
      ),
    ),
  );

  Widget _conflictPrompt() => MaidKitTonalSurface(
    padding: MaidKitInsets.card,
    child: MaidKitEmptyState(
      compact: true,
      icon: Symbols.warning_amber,
      iconColor: Theme.of(context).colorScheme.error,
      title: 'maidCafeExistingInstallation'.tr(),
      description: _message,
    ),
  );

  Widget _notInstalledPrompt(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return MaidKitTonalSurface(
      padding: MaidKitInsets.card,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            'maidCafeNotInstalledTitle'.tr(),
            style: theme.textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: MaidKitSpace.xs),
          Text(
            'maidCafeNotInstalledLead'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: MaidKitSpace.lg),
          MaidKitSectionLabel(
            'maidCafeHowItWorks'.tr(),
            padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
          ),
          _benefitRow(
            icon: Symbols.dns,
            title: 'maidCafeHowItWorksDaemon'.tr(),
            description: 'maidCafeHowItWorksDaemonDesc'.tr(),
          ),
          _benefitRow(
            icon: Symbols.lock,
            title: 'maidCafeHowItWorksChannel'.tr(),
            description: 'maidCafeHowItWorksChannelDesc'.tr(),
          ),
          const SizedBox(height: MaidKitSpace.sm),
          MaidKitSectionLabel(
            'maidCafeWhatYouGet'.tr(),
            padding: const EdgeInsets.only(bottom: MaidKitSpace.sm),
          ),
          _benefitRow(
            icon: Symbols.monitoring,
            title: 'maidCafeBenefitOfflineTitle'.tr(),
            description: 'maidCafeBenefitOfflineDesc'.tr(),
          ),
          _benefitRow(
            icon: Symbols.bolt,
            title: 'maidCafeBenefitWebhookTitle'.tr(),
            description: 'maidCafeBenefitWebhookDesc'.tr(),
          ),
          _benefitRow(
            icon: Symbols.restart_alt,
            title: 'maidCafeBenefitAlwaysOnTitle'.tr(),
            description: 'maidCafeBenefitAlwaysOnDesc'.tr(),
          ),
          const SizedBox(height: MaidKitSpace.sm),
          Wrap(
            spacing: MaidKitSpace.sm,
            runSpacing: MaidKitSpace.sm,
            children: [
              FilledButton.icon(
                onPressed: _busy ? null : _install,
                icon: const Icon(Symbols.download),
                label: Text('maidCafeInstallApplication'.tr()),
              ),
              if (_message != null)
                OutlinedButton.icon(
                  onPressed: _busy ? null : _showDaemonLogs,
                  icon: const Icon(Symbols.article),
                  label: Text('maidCafeViewDaemonLogs'.tr()),
                ),
            ],
          ),
        ],
      ),
    );
  }

  /// The probe could not confirm a running daemon: the check itself failed,
  /// or a detected install did not answer. Never the same claim as "not
  /// installed", which only a completed check may make.
  Widget _unavailablePrompt(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return MaidKitTonalSurface(
      padding: MaidKitInsets.card,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            'maidCafeUnavailableTitle'.tr(),
            style: theme.textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: MaidKitSpace.xs),
          Text(
            'maidCafeUnavailableLead'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: MaidKitSpace.lg),
          Wrap(
            spacing: MaidKitSpace.sm,
            runSpacing: MaidKitSpace.sm,
            children: [
              FilledButton.tonalIcon(
                onPressed: _busy ? null : _probeInstallation,
                icon: const Icon(Symbols.refresh),
                label: Text('maidCafeRetry'.tr()),
              ),
              FilledButton.icon(
                onPressed: _busy ? null : _install,
                icon: const Icon(Symbols.download),
                label: Text('maidCafeInstallApplication'.tr()),
              ),
              if (_message != null)
                OutlinedButton.icon(
                  onPressed: _busy ? null : _showDaemonLogs,
                  icon: const Icon(Symbols.article),
                  label: Text('maidCafeViewDaemonLogs'.tr()),
                ),
            ],
          ),
        ],
      ),
    );
  }

  Widget _benefitRow({
    required IconData icon,
    required String title,
    required String description,
  }) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 20, color: theme.colorScheme.primary),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: theme.textTheme.titleSmall),
                const SizedBox(height: 2),
                Text(description, style: theme.textTheme.bodySmall),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _installationRunning() {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final muted = scheme.onSurfaceVariant;
    final latestVersion = _latestVersion;

    final operationsSection = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        MaidKitSectionLabel('maidCafeOperations'.tr()),
        MaidKitSegmentedList(
          children: [
            ListTile(
              leading: Icon(Symbols.tune, color: scheme.primary),
              title: Text('maidCafeOpenPayloadTab'.tr()),
              subtitle: Text('maidCafeConfigureHint'.tr()),
              trailing: Icon(Symbols.chevron_right, color: muted),
              enabled: !_busy,
              onTap: _busy
                  ? null
                  : () => ref
                        .read(terminalTabsProvider.notifier)
                        .openMaidCafePayload(widget.server),
            ),
            ListTile(
              leading: Icon(Symbols.article, color: muted),
              title: Text('maidCafeViewDaemonLogs'.tr()),
              subtitle: Text('maidCafeViewDaemonLogsHint'.tr()),
              trailing: Icon(Symbols.chevron_right, color: muted),
              enabled: !_busy,
              onTap: _busy ? null : _showDaemonLogs,
            ),
            ListTile(
              leading: Icon(Symbols.monitoring, color: muted),
              title: Text('maidCafeRefreshMetrics'.tr()),
              subtitle: Text('maidCafeRefreshMetricsHint'.tr()),
              trailing: Icon(Symbols.refresh, size: 18, color: muted),
              enabled: !_busy,
              onTap: _busy ? null : () => _refreshMetrics(reloadPanels: true),
            ),
          ],
        ),
      ],
    );

    final maintenanceAndDangerSection = Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        MaidKitSectionLabel('maidCafeMaintenanceSection'.tr()),
        MaidKitSegmentedList(
          children: [
            ListTile(
              leading: Icon(Symbols.update, color: muted),
              title: Text('maidCafeCheckUpdate'.tr()),
              subtitle: Text(
                latestVersion != null
                    ? 'maidCafeUpdateAvailableTitle'.tr(args: [latestVersion])
                    : 'maidCafeCheckUpdateHint'.tr(),
              ),
              trailing: Icon(Symbols.chevron_right, color: muted),
              enabled: !_busy,
              onTap: _busy ? null : _checkForUpdate,
            ),
            ListTile(
              leading: Icon(Symbols.key, color: muted),
              title: Text('maidCafeRotateApiSecret'.tr()),
              subtitle: Text('maidCafeRotateApiSecretHint'.tr()),
              trailing: Icon(Symbols.chevron_right, color: muted),
              enabled: !_busy,
              onTap: _busy ? null : _rotateApiSecret,
            ),
          ],
        ),
        MaidKitSectionLabel('maidCafeDangerZone'.tr()),
        MaidKitSegmentedList(
          children: [
            ListTile(
              leading: Icon(Symbols.delete_outline, color: scheme.error),
              title: Text(
                'maidCafeUninstall'.tr(),
                style: TextStyle(color: scheme.error),
              ),
              subtitle: Text('maidCafeUninstallHint'.tr()),
              trailing: OutlinedButton(
                onPressed: _busy ? null : _uninstall,
                style: ButtonStyle(
                  foregroundColor: WidgetStatePropertyAll(scheme.error),
                ),
                child: Text('maidCafeUninstall'.tr()),
              ),
            ),
          ],
        ),
      ],
    );

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (latestVersion != null) ...[
          const SizedBox(height: MaidKitSpace.md),
          MaidKitTonalSurface(
            color: scheme.primaryContainer.withValues(alpha: 0.35),
            padding: const EdgeInsets.symmetric(
              horizontal: MaidKitSpace.lg,
              vertical: MaidKitSpace.md,
            ),
            child: Row(
              children: [
                Icon(Symbols.upgrade, color: scheme.primary),
                const SizedBox(width: MaidKitSpace.md),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        'maidCafeUpdateAvailableTitle'.tr(
                          args: [latestVersion],
                        ),
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                      if (_streamVersion != null)
                        Text(
                          _streamVersion!,
                          style: theme.textTheme.bodySmall?.copyWith(
                            color: muted,
                          ),
                        ),
                    ],
                  ),
                ),
                const SizedBox(width: MaidKitSpace.md),
                FilledButton.icon(
                  onPressed: _busy ? null : () => _install(updating: true),
                  icon: const Icon(Symbols.download, size: 18),
                  label: Text('maidCafeUpdateApplication'.tr()),
                ),
              ],
            ),
          ),
        ],
        LayoutBuilder(
          builder: (context, constraints) {
            if (constraints.maxWidth < 760) {
              return Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [operationsSection, maintenanceAndDangerSection],
              );
            }
            return Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(child: operationsSection),
                const SizedBox(width: MaidKitSpace.lg),
                Expanded(child: maintenanceAndDangerSection),
              ],
            );
          },
        ),
      ],
    );
  }

  Widget _configEditor(BuildContext context) {
    final config =
        _daemonConfig ??
        MaidCafeDaemonConfig.fromAccessValues(
          id: 'maidkit-${widget.server.id}',
          port: _configuredPort() ?? maidCafeDefaultPort,
          listenHost: _listenHostController.text.trim(),
          transport: _transport,
        );
    return MaidCafeConfigEditor(
      key: ValueKey('maidcafe-config-editor-$_configGeneration'),
      config: config,
      busy: _busy,
      onSave: _saveConfigDraft,
      onEditRaw: _openRawConfigEditor,
      extraSection: MaidCafeEndpointOverrideSection(
        server: widget.server,
        port: _configuredPort() ?? maidCafeDefaultPort,
        busy: _busy,
        onSave: (endpoint) async {
          await ref
              .read(serverRepositoryProvider)
              .setMaidCafeEndpointOverride(widget.server, endpoint);
          _sessionRegistry.invalidate(widget.server);
        },
        onChanged: () => ref.invalidate(serversProvider),
      ),
    );
  }

  Future<void> _saveConfigDraft(MaidCafeDaemonConfig draft) async {
    if (_busy || _stream == null || _state != _MaidCafeState.running) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    final stream = _stream;
    final apiSecret = draft.metricsSecret.trim().isEmpty
        ? stream?.apiSecret ?? generateMaidCafeApiSecret()
        : draft.metricsSecret.trim();
    draft.metricsSecret = apiSecret;
    if (draft.id.trim().isEmpty) draft.id = 'maidkit-${widget.server.id}';
    if (draft.listenHost.trim().isEmpty) draft.listenHost = '127.0.0.1';
    final previousRelay = _daemonConfig?.terminal.relayEnabled;
    _stream = null;
    _sessionRegistry.invalidate(widget.server);
    try {
      final credential = await ref
          .read(serverRepositoryProvider)
          .credentialFor(widget.server);
      final sudoPassword = credential.type == CredentialType.password
          ? credential.password
          : null;
      final manager = ref.read(connectionManagerProvider);
      final roots = _fileRootsForSave;
      if (roots != null) draft.files.roots = List.of(roots);
      // Keep the legacy controllers/state used by the install and endpoint
      // paths in sync with the structured editor.
      _transport = draft.transport;
      _portController.text = '${draft.port}';
      _listenHostController.text = draft.listenHost;
      _daemonIdController.text = draft.id;
      _versionController.text = draft.version;
      _cloudUrlController.text = draft.cloudUrl;
      _cloudSecretController.text = draft.cloudSecret;
      _metricsSecretController.text = apiSecret;
      _metricsIntervalController.text = draft.metricsInterval;
      _logsIntervalController.text = draft.logsInterval;
      _requestTimeoutController.text = draft.requestTimeout;
      _scriptTimeoutController.text = draft.scriptTimeout;
      _slowOpTimeoutController.text = draft.slowOpTimeout;
      _maxBodyBytesController.text = '${draft.maxBodyBytes}';
      _maxConcurrentRunsController.text = '${draft.maxConcurrentRuns}';
      _terminalSecretController.text = draft.terminal.secret;
      _terminalOriginsController.text = draft.terminal.allowedOrigins.join(
        '\n',
      );
      _terminalUsersController.text = draft.terminal.users.join('\n');
      _terminalEnabled = draft.terminal.enabled;
      _terminalEnabledKnown = true;
      _terminalRelayEnabled = draft.terminal.relayEnabled;
      _terminalRelayEnabledKnown = true;

      await runWithDeployTerminal(
        ref: ref,
        title: 'maidCafeSaveConfiguration'.tr(),
        subtitle: widget.server.name,
        command: 'write MaidCafe configuration · restart systemd service',
        run: (onOutput) => manager.runPrivilegedScriptSnippet(
          widget.server.id,
          script: buildMaidCafeConfigFromModelScript(
            currentConfig: _serverConfigText,
            config: draft,
            actions: List.unmodifiable(_actions),
            alarms: List.unmodifiable(_alarms),
            fileRoots: roots,
          ),
          onOutput: onOutput,
          sshUserIsRoot: widget.server.username == 'root',
          sudoPassword: sudoPassword,
        ),
      );
      _serverConfigText = patchMaidCafeConfigFromModel(
        currentConfig: _serverConfigText,
        config: draft,
        fileRoots: roots,
      );
      _daemonConfig = draft.clone();
      await _cacheMaidCafePort(draft.port);
      await ref
          .read(serverRepositoryProvider)
          .updateMaidCafeConfig(
            widget.server,
            daemonUrl: 'http://127.0.0.1:${draft.port}',
            metricsSecret: apiSecret,
          );
      await ref
          .read(serverRepositoryProvider)
          .setMaidCafeTerminalEnabled(widget.server, draft.terminal.enabled);
      await ref
          .read(serverRepositoryProvider)
          .setMaidCafeTerminalUsers(widget.server, draft.terminal.users);
      if (previousRelay != draft.terminal.relayEnabled ||
          _terminalRelayEnabledKnown) {
        await _syncRelayOptIn();
      }
      _savedActions = List.unmodifiable(_actions);
      _savedFileRoots = _fileRoots;
      final opened = await _openStream(port: draft.port, force: true);
      if (!opened) return;
      if (mounted) {
        setState(() {
          _configGeneration++;
          _message = 'maidCafeSaveConfigurationSuccess'.tr();
        });
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.unavailable;
          _message = error.toString();
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _openRawConfigEditor() async {
    if (_busy || _state != _MaidCafeState.running || _stream == null) return;
    var changed = false;
    await showMaidCafeRawConfigEditor(
      context: context,
      location: _transport == 'stdio'
          ? '/etc/maidcafe/config.stdio.toml'
          : '/etc/maidcafe/config.toml',
      load: () async => _serverConfigText,
      apply: (content, restart) async {
        final credential = await ref
            .read(serverRepositoryProvider)
            .credentialFor(widget.server);
        final sudoPassword = credential.type == CredentialType.password
            ? credential.password
            : null;
        final manager = ref.read(connectionManagerProvider);
        final stdio = _transport == 'stdio';
        await runWithDeployTerminal(
          ref: ref,
          title: 'maidCafeRawConfigTitle'.tr(),
          subtitle: widget.server.name,
          command: restart
              ? 'write MaidCafe configuration · restart systemd service'
              : 'write MaidCafe configuration',
          run: (onOutput) => manager.runPrivilegedScriptSnippet(
            widget.server.id,
            script: buildMaidCafeRawConfigScript(
              content: content,
              stdio: stdio,
              restart: restart,
            ),
            onOutput: onOutput,
            sshUserIsRoot: widget.server.username == 'root',
            sudoPassword: sudoPassword,
          ),
        );
        _serverConfigText = content;
        _daemonConfig = MaidCafeDaemonConfig.parse(content);
        changed = true;
        if (restart && !stdio) {
          _closeStream();
        }
      },
    );
    if (changed && mounted) {
      _sessionRegistry.invalidate(widget.server);
      await _probeInstallation();
    }
  }

  /// Alarm thresholds are edited here, in the daemon's own config: the
  /// daemon evaluates each metric sample locally and reports `daemon.alarm.*`
  /// notifications to the cloud, so nothing here calls the cloud API. Saving
  /// deploys the `<kind>.toml` fragments and restarts the daemon.
  Widget _alarmsTab(BuildContext context) {
    final theme = Theme.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: ListView(
            padding: const EdgeInsets.all(MaidKitSpace.lg),
            children: [
              Row(
                children: [
                  Expanded(
                    child: MaidKitSectionLabel(
                      'maidCafeAlarms'.tr(),
                      padding: EdgeInsets.zero,
                    ),
                  ),
                  FilledButton.tonalIcon(
                    onPressed: _busy ? null : () => _editAlarm(context),
                    icon: const Icon(Symbols.add, size: 18),
                    label: Text('maidCafeAddAlarm'.tr()),
                  ),
                ],
              ),
              const SizedBox(height: MaidKitSpace.xs),
              Text(
                'maidCafeAlarmsHint'.tr(),
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: MaidKitSpace.md),
              if (_alarms.isEmpty)
                MaidKitTonalSurface(
                  child: MaidKitEmptyState(
                    compact: true,
                    icon: Symbols.speed,
                    title: 'maidCafeNoAlarms'.tr(),
                  ),
                )
              else
                MaidKitSegmentedList(
                  children: [
                    for (final alarm in _alarms) _alarmTile(context, alarm),
                  ],
                ),
            ],
          ),
        ),
        _stickyFooter(
          context,
          leading: const SizedBox.shrink(),
          actions: [
            FilledButton.icon(
              onPressed: _busy ? null : _saveAlarms,
              icon: const Icon(Symbols.save, size: 18),
              label: Text('maidCafeSaveAlarms'.tr()),
            ),
          ],
        ),
      ],
    );
  }

  Future<void> _saveAlarms() async {
    if (_busy || _stream == null || _state != _MaidCafeState.running) return;
    setState(() {
      _busy = true;
      _message = null;
    });
    _stream = null;
    _sessionRegistry.invalidate(widget.server);
    try {
      final credential = await ref
          .read(serverRepositoryProvider)
          .credentialFor(widget.server);
      final sudoPassword = credential.type == CredentialType.password
          ? credential.password
          : null;
      final manager = ref.read(connectionManagerProvider);
      final stdio = _transport == 'stdio';
      await runWithDeployTerminal(
        ref: ref,
        title: 'maidCafeAlarms'.tr(),
        subtitle: widget.server.name,
        command: stdio
            ? 'write alarm fragments'
            : 'write alarm fragments · restart systemd service',
        run: (onOutput) => manager.runPrivilegedScriptSnippet(
          widget.server.id,
          script:
              buildMaidCafeAlarmFragmentsScript(
                List.unmodifiable(_alarms),
                stdio: stdio,
              ) +
              (stdio
                  ? ''
                  : '\nsystemctl reload maidcafe-daemon 2>/dev/null || systemctl restart maidcafe-daemon\n'),
          onOutput: onOutput,
          sshUserIsRoot: widget.server.username == 'root',
          sudoPassword: sudoPassword,
        ),
      );
      final port = await _resolveMaidCafePort();
      final opened = await _openStream(port: port, force: true);
      if (!opened) return;
      if (mounted) {
        setState(() => _message = 'maidCafeAlarmsSaved'.tr());
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _state = _MaidCafeState.unavailable;
          _message = error.toString();
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _alarmTile(BuildContext context, MaidCafeAlarmDefinition alarm) {
    final scheme = Theme.of(context).colorScheme;
    final (icon, kindLabel) = switch (alarm.kind) {
      'cpu_percent' => (Symbols.memory, 'maidCafeCpuAlarm'.tr()),
      'memory_used_percent' => (Symbols.speed, 'maidCafeMemoryAlarm'.tr()),
      'disk_used_percent' => (Symbols.hard_drive, 'maidCafeDiskAlarm'.tr()),
      _ => (Symbols.deployed_code, 'maidCafeContainerAlarm'.tr()),
    };
    final detail = alarm.kind == 'container_down'
        ? (alarm.target.isEmpty ? null : alarm.target)
        : '${alarm.threshold.toStringAsFixed(0)}%';
    final cooldown = 'maidCafeAlarmCooldownLabel'.tr(
      args: ['${alarm.cooldownSeconds ~/ 60}'],
    );
    return ListTile(
      leading: Icon(icon, color: scheme.primary),
      title: Text(kindLabel),
      subtitle: Text([?detail, cooldown].join(' · ')),
      enabled: !_busy,
      onTap: _busy ? null : () => _editAlarm(context, alarm),
      trailing: IconButton(
        tooltip: 'commonDelete'.tr(),
        visualDensity: VisualDensity.compact,
        onPressed: _busy ? null : () => _removeAlarm(alarm),
        icon: Icon(
          Symbols.delete_outline,
          size: 18,
          color: scheme.onSurfaceVariant,
        ),
      ),
    );
  }

  Future<void> _editAlarm(
    BuildContext context, [
    MaidCafeAlarmDefinition? existing,
  ]) async {
    final alarm = await showModalBottomSheet<MaidCafeAlarmDefinition>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (context) => _AlarmEditorSheet(initial: existing),
    );
    if (alarm == null || !context.mounted) return;
    setState(() {
      // One alarm per kind and target; editing the same condition replaces it.
      _alarms = List.unmodifiable([
        ..._alarms.where(
          (current) =>
              current.kind != alarm.kind || current.target != alarm.target,
        ),
        alarm,
      ]);
    });
  }

  void _removeAlarm(MaidCafeAlarmDefinition alarm) {
    setState(() {
      _alarms = List.unmodifiable(
        _alarms.where((current) => current.kind != alarm.kind),
      );
    });
  }
}

/// Install/update sheet: channel selection, script explanation, and the exact
/// script, arranged as a stepper. Fresh installs must visit every tab before
/// the install button unlocks; updates only need a channel chosen.
class MaidCafeInstallSheet extends StatefulWidget {
  const MaidCafeInstallSheet({
    super.key,
    required this.channels,
    required this.updating,
    required this.transport,
    required this.scriptBuilder,
  });

  final List<DistributionChannel> channels;
  final bool updating;
  final String transport;

  /// Builds the exact install script for a chosen channel so the user can
  /// review what will run on the server before anything is executed.
  final Future<String> Function(String channel) scriptBuilder;

  @override
  State<MaidCafeInstallSheet> createState() => MaidCafeInstallSheetState();
}

class MaidCafeInstallSheetState extends State<MaidCafeInstallSheet>
    with SingleTickerProviderStateMixin {
  static const _tabCount = 3;

  late final TabController _tabController;
  String? _selectedChannel;
  final Set<int> _visited = <int>{0};
  int _currentTab = 0;
  Future<String>? _scriptFuture;

  bool get _channelChosen => _selectedChannel != null;

  /// Updates skip the review gate; fresh installs must have seen all tabs.
  bool get _reviewed => widget.updating || _visited.length == _tabCount;

  bool get _canInstall => _channelChosen && _reviewed;

  @override
  void initState() {
    super.initState();
    _tabController = TabController(length: _tabCount, vsync: this);
    _tabController.addListener(_onTabChanged);
  }

  @override
  void dispose() {
    _tabController.dispose();
    super.dispose();
  }

  void _onTabChanged() {
    final index = _tabController.index;
    if (index == _currentTab) return;
    _currentTab = index;
    setState(() => _visited.add(index));
  }

  void _selectChannel(String name) {
    setState(() {
      _selectedChannel = name;
      _scriptFuture = null;
    });
    _goTo(1);
  }

  void _goTo(int index) {
    if (index < 0 || index >= _tabCount) return;
    setState(() {
      _currentTab = index;
      _visited.add(index);
    });
    _tabController.animateTo(index);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return FractionallySizedBox(
      heightFactor: 0.86,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 12, 8, 0),
            child: Row(
              children: [
                Icon(Symbols.local_cafe, size: 22, color: scheme.primary),
                const SizedBox(width: 10),
                Expanded(
                  child: Text(
                    widget.updating
                        ? 'maidCafeUpdateApplication'.tr()
                        : 'maidCafeInstallApplication'.tr(),
                    style: theme.textTheme.titleLarge,
                  ),
                ),
                IconButton(
                  tooltip: 'commonClose'.tr(),
                  onPressed: () => Navigator.pop(context),
                  icon: const Icon(Symbols.close),
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
          TabBar(
            controller: _tabController,
            tabs: [
              Tab(
                icon: const Icon(Symbols.sell, size: 18),
                text: 'maidCafeInstallStepChannel'.tr(),
              ),
              Tab(
                icon: const Icon(Symbols.info, size: 18),
                text: 'maidCafeInstallStepExplain'.tr(),
              ),
              Tab(
                icon: const Icon(Symbols.code, size: 18),
                text: 'maidCafeInstallStepScript'.tr(),
              ),
            ],
          ),
          Expanded(
            child: TabBarView(
              controller: _tabController,
              children: [
                _buildChannelTab(context),
                _buildExplainTab(context),
                _buildScriptTab(context),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 10, 16, 16),
            child: Row(
              children: [
                TextButton(
                  onPressed: () => Navigator.pop(context),
                  child: Text('maidCafeCancel'.tr()),
                ),
                const Spacer(),
                if (_currentTab > 0)
                  TextButton(
                    onPressed: () => _goTo(_currentTab - 1),
                    child: Text('maidCafeInstallBack'.tr()),
                  ),
                const SizedBox(width: 8),
                if (_currentTab < _tabCount - 1)
                  FilledButton(
                    onPressed: _currentTab == 0 && !_channelChosen
                        ? null
                        : () => _goTo(_currentTab + 1),
                    child: Text('maidCafeInstallNext'.tr()),
                  )
                else
                  FilledButton.icon(
                    onPressed: _canInstall
                        ? () => Navigator.pop(context, _selectedChannel)
                        : null,
                    icon: const Icon(Symbols.download),
                    label: Text(
                      widget.updating
                          ? 'maidCafeUpdateApplication'.tr()
                          : 'maidCafeInstallApplication'.tr(),
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildChannelTab(BuildContext context) => ListView(
    padding: const EdgeInsets.all(16),
    children: [
      Text('maidCafeSelectChannelHint'.tr()),
      const SizedBox(height: 12),
      MaidCafeInstallChannelPicker(
        channels: widget.channels,
        selected: _selectedChannel,
        onSelected: _selectChannel,
      ),
    ],
  );

  Widget _buildExplainTab(BuildContext context) {
    final steps = widget.transport == 'stdio' ? _stdioSteps() : _systemdSteps();
    return ListView(
      padding: const EdgeInsets.all(20),
      children: [
        Text('maidCafeInstallExplainLead'.tr()),
        const SizedBox(height: 16),
        for (final step in steps)
          _installStepRow(
            icon: step.$1,
            title: step.$2.tr(),
            description: step.$3.tr(),
          ),
      ],
    );
  }

  List<(IconData, String, String)> _systemdSteps() => const [
    (
      Symbols.download,
      'maidCafeInstallStepCurlTitle',
      'maidCafeInstallStepCurlDesc',
    ),
    (
      Symbols.cloud_download,
      'maidCafeInstallStepDownloadTitle',
      'maidCafeInstallStepDownloadDesc',
    ),
    (
      Symbols.terminal,
      'maidCafeInstallStepBinaryTitle',
      'maidCafeInstallStepBinaryDesc',
    ),
    (
      Symbols.person_add,
      'maidCafeInstallStepUserTitle',
      'maidCafeInstallStepUserDesc',
    ),
    (
      Symbols.tune,
      'maidCafeInstallStepConfigTitle',
      'maidCafeInstallStepConfigDesc',
    ),
    (
      Symbols.power,
      'maidCafeInstallStepSystemdTitle',
      'maidCafeInstallStepSystemdDesc',
    ),
    (
      Symbols.fact_check,
      'maidCafeInstallStepHealthTitle',
      'maidCafeInstallStepHealthDesc',
    ),
  ];

  List<(IconData, String, String)> _stdioSteps() => const [
    (
      Symbols.download,
      'maidCafeInstallStepCurlTitle',
      'maidCafeInstallStepCurlDesc',
    ),
    (
      Symbols.cloud_download,
      'maidCafeInstallStepDownloadTitle',
      'maidCafeInstallStepDownloadDesc',
    ),
    (
      Symbols.terminal,
      'maidCafeInstallStepBinaryTitle',
      'maidCafeInstallStepBinaryDesc',
    ),
    (
      Symbols.tune,
      'maidCafeInstallStepStdioConfigTitle',
      'maidCafeInstallStepStdioConfigDesc',
    ),
    (
      Symbols.code,
      'maidCafeInstallStepStdioNoteTitle',
      'maidCafeInstallStepStdioNoteDesc',
    ),
  ];

  Widget _installStepRow({
    required IconData icon,
    required String title,
    required String description,
  }) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(bottom: 14),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 20, color: theme.colorScheme.primary),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: theme.textTheme.titleSmall),
                const SizedBox(height: 2),
                Text(description, style: theme.textTheme.bodySmall),
              ],
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildScriptTab(BuildContext context) {
    final theme = Theme.of(context);
    final channel = _selectedChannel;
    if (channel == null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text(
            'maidCafeInstallSelectChannelFirst'.tr(),
            textAlign: TextAlign.center,
          ),
        ),
      );
    }
    final future = _scriptFuture ??= widget.scriptBuilder(channel);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
          child: Text(
            'maidCafeInstallScriptNote'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
        ),
        Expanded(
          child: FutureBuilder<String>(
            future: future,
            builder: (context, snapshot) {
              if (snapshot.connectionState != ConnectionState.done) {
                return const Center(child: CircularProgressIndicator());
              }
              final error = snapshot.error;
              if (error != null) {
                return SingleChildScrollView(
                  padding: const EdgeInsets.all(20),
                  child: SelectableText('$error'),
                );
              }
              return SingleChildScrollView(
                padding: const EdgeInsets.all(16),
                child: Container(
                  width: double.infinity,
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: theme.colorScheme.surfaceContainerHighest,
                    borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                  ),
                  child: SelectableText(
                    snapshot.data ?? '',
                    style: theme.textTheme.bodySmall?.copyWith(
                      fontFamily: 'monospace',
                      fontSize: 11,
                    ),
                  ),
                ),
              );
            },
          ),
        ),
      ],
    );
  }
}

/// One file root: the path the daemon serves, and whether writing there needs
/// root through the helper.
///
/// A privileged root is the whole reason this editor exists — it is how a
/// browser edits a file root owns — so the card states plainly what enabling it
/// installs: a profile in the helper's own file and a sudoers rule scoped to the
/// helper, neither of which is a general root shell.
class _MaidCafeRootCard extends StatefulWidget {
  const _MaidCafeRootCard({
    super.key,
    required this.root,
    required this.busy,
    required this.onChanged,
    required this.onDelete,
    this.onSubmit,
    this.composer = false,
  });

  final MaidCafeFileRoot root;
  final bool busy;
  final ValueChanged<MaidCafeFileRoot> onChanged;
  final VoidCallback onDelete;

  /// Adds the root. Only the composer has one; a saved card edits in place.
  final ValueChanged<MaidCafeFileRoot>? onSubmit;
  final bool composer;

  @override
  State<_MaidCafeRootCard> createState() => _MaidCafeRootCardState();
}

class _MaidCafeRootCardState extends State<_MaidCafeRootCard> {
  late final TextEditingController _path;
  late final TextEditingController _profile;
  late bool _privileged;
  late List<String> _modes;

  /// The modes the helper accepts. Anything else is refused at install, so the
  /// editor only offers a choice that can work.
  static const _modeChoices = ['0644', '0640', '0600', '0755', '0750', '0700'];

  @override
  void initState() {
    super.initState();
    _path = TextEditingController(text: widget.root.path);
    _profile = TextEditingController(text: widget.root.profile);
    _privileged = widget.root.privileged;
    _modes = widget.root.modes.isEmpty
        ? ['0644', '0640']
        : List.of(widget.root.modes);
  }

  @override
  void dispose() {
    _path.dispose();
    _profile.dispose();
    super.dispose();
  }

  MaidCafeFileRoot get _current => MaidCafeFileRoot(
    path: _path.text.trim(),
    privileged: _privileged,
    profile: _privileged ? _profile.text.trim() : '',
    modes: _privileged ? _modes : const ['0644', '0640'],
  );

  void _report() => widget.onChanged(_current);

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final valid = _current.isValid;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            TextField(
              controller: _path,
              enabled: !widget.busy,
              decoration: InputDecoration(
                labelText: 'maidCafeRootPath'.tr(),
                hintText: '/srv/app',
                isDense: true,
                border: const OutlineInputBorder(),
              ),
              onChanged: (_) {
                _report();
                setState(() {});
              },
            ),
            const SizedBox(height: 8),
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              value: _privileged,
              onChanged: widget.busy
                  ? null
                  : (value) {
                      setState(() => _privileged = value);
                      _report();
                    },
              title: Text('maidCafeRootPrivileged'.tr()),
              subtitle: Text(
                _privileged
                    ? 'maidCafeRootPrivilegedOn'.tr()
                    : 'maidCafeRootPrivilegedOff'.tr(),
                style: theme.textTheme.bodySmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
            ),
            if (_privileged) ...[
              TextField(
                controller: _profile,
                enabled: !widget.busy,
                decoration: InputDecoration(
                  labelText: 'maidCafeRootProfile'.tr(),
                  hintText: 'nginx',
                  isDense: true,
                  border: const OutlineInputBorder(),
                ),
                onChanged: (_) {
                  _report();
                  setState(() {});
                },
              ),
              const SizedBox(height: 12),
              Text('maidCafeRootModes'.tr(), style: theme.textTheme.labelLarge),
              const SizedBox(height: 4),
              Wrap(
                spacing: 8,
                children: [
                  for (final mode in _modeChoices)
                    FilterChip(
                      label: Text(mode),
                      selected: _modes.contains(mode),
                      onSelected: widget.busy
                          ? null
                          : (selected) {
                              setState(() {
                                if (selected) {
                                  if (!_modes.contains(mode)) _modes.add(mode);
                                } else {
                                  _modes.remove(mode);
                                }
                                if (_modes.isEmpty) _modes.add(mode);
                              });
                              _report();
                            },
                    ),
                ],
              ),
            ],
            if (!valid && _path.text.trim().isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(
                'maidCafeRootInvalid'.tr(),
                style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
              ),
            ],
            const SizedBox(height: 8),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                TextButton.icon(
                  onPressed: widget.busy ? null : widget.onDelete,
                  icon: const Icon(Symbols.delete),
                  label: Text(
                    widget.composer
                        ? 'maidCafeCancel'.tr()
                        : 'maidCafeRemoveRoot'.tr(),
                  ),
                ),
                if (widget.onSubmit != null) ...[
                  const SizedBox(width: 8),
                  FilledButton.icon(
                    onPressed:
                        widget.busy || !valid || _path.text.trim().isEmpty
                        ? null
                        : () => widget.onSubmit!(_current),
                    icon: const Icon(Symbols.add),
                    label: Text('maidCafeAddRoot'.tr()),
                  ),
                ],
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _MaidCafeActionCard extends StatefulWidget {
  const _MaidCafeActionCard({
    super.key,
    required this.action,
    required this.busy,
    required this.running,
    required this.onChanged,
    required this.onRun,
    required this.onDelete,
    this.result,
  });

  final MaidCafeActionDefinition action;
  final bool busy;
  final bool running;
  final Map<String, dynamic>? result;
  final ValueChanged<MaidCafeActionDefinition> onChanged;
  final VoidCallback onRun;
  final VoidCallback onDelete;

  @override
  State<_MaidCafeActionCard> createState() => _MaidCafeActionCardState();
}

class _MaidCafeActionCardState extends State<_MaidCafeActionCard> {
  late final CodeController _scriptController;
  late final TextEditingController _displayNameController;
  late final TextEditingController _cwdController;
  late final TextEditingController _userController;
  late final TextEditingController _timeoutController;
  // The whole card configuration — display name, script body, execution
  // settings and notify toggles — folds away so a configured action reads as
  // a compact run surface. The run result stays visible either way.
  var _configExpanded = false;

  @override
  void initState() {
    super.initState();
    _scriptController = CodeController(
      text: widget.action.script,
      language: bash.bash,
    );
    _displayNameController = TextEditingController(
      text: widget.action.displayName ?? '',
    );
    _cwdController = TextEditingController(
      text: widget.action.workingDirectory ?? '',
    );
    _userController = TextEditingController(text: widget.action.user ?? '');
    _timeoutController = TextEditingController(
      text: widget.action.scriptTimeout ?? '',
    );
  }

  @override
  void didUpdateWidget(_MaidCafeActionCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    // External changes (reload after reconnect, discard) replace the script;
    // edits that originated here already match and are left alone so the
    // caret is not disturbed.
    if (widget.action.script != _scriptController.text) {
      _scriptController.text = widget.action.script;
    }
    if (widget.action.displayName != _displayNameController.text) {
      _displayNameController.text = widget.action.displayName ?? '';
    }
    if (widget.action.workingDirectory != _cwdController.text) {
      _cwdController.text = widget.action.workingDirectory ?? '';
    }
    if (widget.action.user != _userController.text) {
      _userController.text = widget.action.user ?? '';
    }
    if (widget.action.scriptTimeout != _timeoutController.text) {
      _timeoutController.text = widget.action.scriptTimeout ?? '';
    }
  }

  @override
  void dispose() {
    _scriptController.dispose();
    _displayNameController.dispose();
    _cwdController.dispose();
    _userController.dispose();
    _timeoutController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final action = widget.action;
    final variables = maidCafeActionTemplateVariables(action.script);
    return MaidKitTonalSurface(
      borderRadius: BorderRadius.circular(MaidKitRadius.md),
      child: Padding(
        padding: MaidKitInsets.card,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                IconButton(
                  tooltip: _configExpanded
                      ? 'maidCafeActionConfigCollapse'.tr()
                      : 'maidCafeActionConfigExpand'.tr(),
                  onPressed: () =>
                      setState(() => _configExpanded = !_configExpanded),
                  icon: AnimatedRotation(
                    turns: _configExpanded ? 0.5 : 0,
                    duration: MediaQuery.disableAnimationsOf(context)
                        ? Duration.zero
                        : const Duration(milliseconds: 150),
                    child: const Icon(Symbols.expand_more),
                  ),
                ),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        action.displayName?.trim().isNotEmpty ?? false
                            ? action.displayName!.trim()
                            : action.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.titleSmall?.copyWith(
                          fontFamily:
                              action.displayName?.trim().isNotEmpty ?? false
                              ? null
                              : MaidKitFonts.mono,
                        ),
                      ),
                      if ((action.displayName?.trim().isNotEmpty ?? false) &&
                          action.displayName!.trim() != action.name)
                        Text(
                          action.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                            fontFamily: MaidKitFonts.mono,
                          ),
                        ),
                      if (variables.isNotEmpty)
                        Text(
                          variables
                              .map((variable) => '{{ $variable }}')
                              .join('  '),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.labelSmall?.copyWith(
                            color: scheme.onSurfaceVariant,
                            fontFamily: MaidKitFonts.mono,
                          ),
                        ),
                    ],
                  ),
                ),
                const SizedBox(width: 8),
                Switch(
                  value: action.enabled,
                  onChanged: widget.busy
                      ? null
                      : (value) =>
                            widget.onChanged(action.copyWith(enabled: value)),
                ),
                IconButton(
                  tooltip: 'maidCafeRunAction'.tr(),
                  onPressed: widget.busy ? null : widget.onRun,
                  icon: widget.running
                      ? const SizedBox(
                          width: 18,
                          height: 18,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Symbols.play_arrow),
                ),
                IconButton(
                  tooltip: 'maidCafeRemoveAction'.tr(),
                  onPressed: widget.busy ? null : widget.onDelete,
                  icon: const Icon(Symbols.delete_outline),
                ),
              ],
            ),
            if (_configExpanded) ...[
              const SizedBox(height: 12),
              TextField(
                controller: _displayNameController,
                enabled: !widget.busy,
                onChanged: (text) => widget.onChanged(
                  action.copyWith(
                    displayName: text.trim().isEmpty ? null : text.trim(),
                  ),
                ),
                decoration: InputDecoration(
                  labelText: 'maidCafeActionDisplayName'.tr(),
                  isDense: true,
                ),
              ),
              const SizedBox(height: 12),
              _MaidCafeScriptField(
                controller: _scriptController,
                onChanged: (text) =>
                    widget.onChanged(action.copyWith(script: text)),
              ),
              const SizedBox(height: 16),
              _MaidCafeExecutionSection(
                cwdController: _cwdController,
                userController: _userController,
                timeoutController: _timeoutController,
                environment: action.environment,
                enabled: !widget.busy,
                // Configured actions collapse to a compact run surface; the
                // composer (the definition moment) stays expanded.
                initiallyExpanded: false,
                onCwdChanged: (text) => widget.onChanged(
                  action.copyWith(
                    workingDirectory: text.trim().isEmpty ? null : text.trim(),
                  ),
                ),
                onUserChanged: (text) => widget.onChanged(
                  action.copyWith(
                    user: text.trim().isEmpty ? null : text.trim(),
                  ),
                ),
                onTimeoutChanged: (text) => widget.onChanged(
                  action.copyWith(
                    scriptTimeout: text.trim().isEmpty ? null : text.trim(),
                  ),
                ),
                onEnvironmentChanged: (environment) =>
                    widget.onChanged(action.copyWith(environment: environment)),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  FilterChip(
                    label: Text('maidCafeNotifyOnSuccess'.tr()),
                    selected: action.notifyOnSuccess,
                    onSelected: widget.busy
                        ? null
                        : (value) => widget.onChanged(
                            action.copyWith(notifyOnSuccess: value),
                          ),
                  ),
                  FilterChip(
                    label: Text('maidCafeNotifyOnFailure'.tr()),
                    selected: action.notifyOnFailure,
                    onSelected: widget.busy
                        ? null
                        : (value) => widget.onChanged(
                            action.copyWith(notifyOnFailure: value),
                          ),
                  ),
                ],
              ),
            ],
            if (widget.result != null) ...[
              const SizedBox(height: 12),
              _MaidCafeActionResultView(result: widget.result!),
            ],
          ],
        ),
      ),
    );
  }
}

/// Working directory, run-as user, timeout and environment inputs for an
/// action. Collapsible so a configured action's card stays compact; the
/// composer keeps it expanded while a new action is being defined.
class _MaidCafeExecutionSection extends StatefulWidget {
  const _MaidCafeExecutionSection({
    required this.cwdController,
    required this.userController,
    required this.timeoutController,
    required this.environment,
    required this.onEnvironmentChanged,
    this.onCwdChanged,
    this.onUserChanged,
    this.onTimeoutChanged,
    this.enabled = true,
    this.initiallyExpanded = true,
  });

  final TextEditingController cwdController;
  final TextEditingController userController;
  final TextEditingController timeoutController;
  final Map<String, String> environment;
  final ValueChanged<Map<String, String>> onEnvironmentChanged;
  final ValueChanged<String>? onCwdChanged;
  final ValueChanged<String>? onUserChanged;
  final ValueChanged<String>? onTimeoutChanged;
  final bool enabled;
  final bool initiallyExpanded;

  @override
  State<_MaidCafeExecutionSection> createState() =>
      _MaidCafeExecutionSectionState();
}

class _MaidCafeExecutionSectionState extends State<_MaidCafeExecutionSection> {
  late var _expanded = widget.initiallyExpanded;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        InkWell(
          onTap: () => setState(() => _expanded = !_expanded),
          borderRadius: BorderRadius.circular(MaidKitRadius.xs),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Row(
              children: [
                Text(
                  'maidCafeActionExecution'.tr(),
                  style: theme.textTheme.titleSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
                const Spacer(),
                AnimatedRotation(
                  turns: _expanded ? 0.5 : 0,
                  duration: MediaQuery.disableAnimationsOf(context)
                      ? Duration.zero
                      : const Duration(milliseconds: 150),
                  child: Icon(
                    Symbols.expand_more,
                    size: 20,
                    color: scheme.onSurfaceVariant,
                  ),
                ),
              ],
            ),
          ),
        ),
        if (_expanded) ...[
          const SizedBox(height: 8),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: TextField(
                  controller: widget.cwdController,
                  enabled: widget.enabled,
                  onChanged: widget.onCwdChanged,
                  decoration: InputDecoration(
                    labelText: 'maidCafeActionCwd'.tr(),
                    hintText: '/srv/myapp',
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: TextField(
                  controller: widget.userController,
                  enabled: widget.enabled,
                  onChanged: widget.onUserChanged,
                  decoration: InputDecoration(
                    labelText: 'maidCafeActionUser'.tr(),
                    hintText: 'deploy',
                  ),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: TextField(
                  controller: widget.timeoutController,
                  enabled: widget.enabled,
                  onChanged: widget.onTimeoutChanged,
                  decoration: InputDecoration(
                    labelText: 'maidCafeActionTimeout'.tr(),
                    hintText: '30s',
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          _MaidCafeEnvEditor(
            environment: widget.environment,
            enabled: widget.enabled,
            onChanged: widget.onEnvironmentChanged,
          ),
          const SizedBox(height: 6),
          Text(
            'maidCafeActionExecutionHint'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          ),
        ],
      ],
    );
  }
}

/// Key/value rows for an action's environment variables. Rows with an empty
/// name are ignored when collecting the map, so a half-filled row never
/// blocks saving; the "Add variable" button appends a fresh row.
class _MaidCafeEnvEditor extends StatefulWidget {
  const _MaidCafeEnvEditor({
    required this.environment,
    required this.onChanged,
    this.enabled = true,
  });

  final Map<String, String> environment;
  final ValueChanged<Map<String, String>> onChanged;
  final bool enabled;

  @override
  State<_MaidCafeEnvEditor> createState() => _MaidCafeEnvEditorState();
}

class _MaidCafeEnvEditorState extends State<_MaidCafeEnvEditor> {
  final List<TextEditingController> _keys = [];
  final List<TextEditingController> _values = [];

  @override
  void initState() {
    super.initState();
    _syncRows();
  }

  @override
  void didUpdateWidget(_MaidCafeEnvEditor oldWidget) {
    super.didUpdateWidget(oldWidget);
    // Rebuild rows only when the environment changed somewhere else
    // (reload, discard); edits that originated here already match.
    if (!_matchesCurrent(widget.environment)) _syncRows();
  }

  @override
  void dispose() {
    _disposeRows();
    super.dispose();
  }

  void _disposeRows() {
    for (final controller in _keys) {
      controller.dispose();
    }
    for (final controller in _values) {
      controller.dispose();
    }
    _keys.clear();
    _values.clear();
  }

  void _syncRows() {
    _disposeRows();
    final entries = widget.environment.entries.toList()
      ..sort((a, b) => a.key.compareTo(b.key));
    for (final entry in entries) {
      _keys.add(TextEditingController(text: entry.key));
      _values.add(TextEditingController(text: entry.value));
    }
  }

  Map<String, String> _collect() {
    final result = <String, String>{};
    for (var i = 0; i < _keys.length; i++) {
      final key = _keys[i].text.trim();
      if (key.isNotEmpty) result[key] = _values[i].text;
    }
    return result;
  }

  bool _matchesCurrent(Map<String, String> environment) {
    final collected = _collect();
    if (collected.length != environment.length) return false;
    for (final entry in environment.entries) {
      if (collected[entry.key] != entry.value) return false;
    }
    return true;
  }

  void _notify() => widget.onChanged(_collect());

  void _addRow() {
    setState(() {
      _keys.add(TextEditingController());
      _values.add(TextEditingController());
    });
  }

  void _removeRow(int index) {
    setState(() {
      _keys.removeAt(index).dispose();
      _values.removeAt(index).dispose();
      _notify();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (var i = 0; i < _keys.length; i++)
          Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(
                  child: TextField(
                    controller: _keys[i],
                    enabled: widget.enabled,
                    onChanged: (_) => _notify(),
                    decoration: InputDecoration(
                      labelText: 'maidCafeActionEnvKey'.tr(),
                      isDense: true,
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: TextField(
                    controller: _values[i],
                    enabled: widget.enabled,
                    onChanged: (_) => _notify(),
                    decoration: InputDecoration(
                      labelText: 'maidCafeActionEnvValue'.tr(),
                      isDense: true,
                    ),
                  ),
                ),
                const SizedBox(width: 4),
                IconButton(
                  tooltip: 'maidCafeActionEnvRemove'.tr(),
                  onPressed: widget.enabled ? () => _removeRow(i) : null,
                  icon: const Icon(Symbols.remove_circle_outline, size: 18),
                ),
              ],
            ),
          ),
        Align(
          alignment: Alignment.centerLeft,
          child: OutlinedButton.icon(
            onPressed: widget.enabled ? _addRow : null,
            icon: const Icon(Symbols.add, size: 16),
            label: Text('maidCafeActionEnvAdd'.tr()),
          ),
        ),
      ],
    );
  }
}

/// Syntax-highlighted bash editor used for action script bodies.
class _MaidCafeScriptField extends StatelessWidget {
  const _MaidCafeScriptField({
    required this.controller,
    required this.onChanged,
    this.focusNode,
  });

  static const _height = 168.0;

  final CodeController controller;
  final ValueChanged<String> onChanged;
  final FocusNode? focusNode;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return SizedBox(
      height: _height,
      child: Material(
        color: scheme.surfaceContainerLowest,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        ),
        clipBehavior: Clip.antiAlias,
        child: CodeTheme(
          data: CodeThemeData(
            styles: {
              'root': TextStyle(
                color: scheme.onSurface,
                backgroundColor: scheme.surfaceContainerLowest,
                fontFamily: MaidKitFonts.mono,
              ),
              'comment': TextStyle(color: scheme.onSurfaceVariant),
              'keyword': TextStyle(color: scheme.primary),
              'string': TextStyle(color: scheme.tertiary),
              'number': TextStyle(color: scheme.secondary),
              'literal': TextStyle(color: scheme.secondary),
              'built_in': TextStyle(color: scheme.primary),
            },
          ),
          child: CodeField(
            controller: controller,
            focusNode: focusNode,
            expands: true,
            wrap: false,
            padding: const EdgeInsets.all(12),
            textStyle: const TextStyle(
              fontFamily: MaidKitFonts.mono,
              fontSize: 13,
              height: 1.45,
            ),
            gutterStyle: GutterStyle(
              textStyle: TextStyle(
                color: scheme.onSurfaceVariant,
                fontSize: 12,
              ),
              showErrors: false,
              showFoldingHandles: false,
            ),
            onChanged: onChanged,
          ),
        ),
      ),
    );
  }
}

/// Compact one-line execution record from the daemon audit log. Tapping
/// opens the full captured output in a sheet.
class _MaidCafeAuditRow extends StatelessWidget {
  const _MaidCafeAuditRow({required this.entry, required this.onTap});

  final MaidCafeAuditEntry entry;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final ok = entry.ok;
    final invokedBy = entry.invokedBy;
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(
          horizontal: MaidKitSpace.lg,
          vertical: MaidKitSpace.md,
        ),
        child: Row(
          children: [
            Icon(
              ok ? Symbols.check_circle : Symbols.error,
              size: 18,
              color: ok ? scheme.primary : scheme.error,
            ),
            const SizedBox(width: MaidKitSpace.md),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Flexible(
                        child: Text(
                          entry.label,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: theme.textTheme.bodyMedium?.copyWith(
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ),
                      const SizedBox(width: MaidKitSpace.sm),
                      Badge(
                        label: Text(entry.source),
                        backgroundColor: scheme.secondaryContainer,
                        textColor: scheme.onSecondaryContainer,
                      ),
                    ],
                  ),
                  const SizedBox(height: MaidKitSpace.xxs),
                  Text(
                    '${invokedBy ?? 'unknown'.tr()} · exit ${entry.exitCode} · ${entry.durationMs}ms',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: theme.textTheme.labelSmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                      fontFamily: MaidKitFonts.mono,
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(width: MaidKitSpace.sm),
            Text(
              _formatAuditTime(entry.timestamp),
              style: theme.textTheme.labelSmall?.copyWith(
                color: scheme.onSurfaceVariant,
                fontFeatures: const [FontFeature.tabularFigures()],
              ),
            ),
            const SizedBox(width: MaidKitSpace.xs),
            Icon(
              Symbols.chevron_right,
              size: 16,
              color: scheme.onSurfaceVariant,
            ),
          ],
        ),
      ),
    );
  }
}

String _formatAuditTime(DateTime time) {
  final now = DateTime.now();
  final clock =
      '${time.hour.toString().padLeft(2, '0')}:'
      '${time.minute.toString().padLeft(2, '0')}';
  if (time.year == now.year && time.month == now.month && time.day == now.day) {
    return clock;
  }
  return '${time.month}/${time.day} $clock';
}

/// Compact run result for one action: exit code plus stdout/stderr panes.
class _MaidCafeActionResultView extends StatelessWidget {
  const _MaidCafeActionResultView({required this.result});

  final Map<String, dynamic> result;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final ok = result['ok'] == true;
    // The daemon responds with snake_case keys; `exit_code` is what the
    // action endpoint returns, not `exitCode`.
    final exitCode = result['exit_code'];
    final stdout = result['stdout']?.toString() ?? '';
    final stderr = result['stderr']?.toString() ?? '';
    return DecoratedBox(
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(MaidKitRadius.sm),
      ),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Icon(
                  ok ? Symbols.check_circle : Symbols.error,
                  size: 18,
                  color: ok ? scheme.primary : scheme.error,
                ),
                const SizedBox(width: 8),
                Text(
                  ok
                      ? 'maidCafeActionCompleted'.tr()
                      : 'maidCafeActionFailed'.tr(),
                  style: theme.textTheme.bodySmall,
                ),
                const Spacer(),
                Text(
                  '${'maidCafeActionExitCode'.tr()} $exitCode',
                  style: theme.textTheme.labelSmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                    fontFamily: MaidKitFonts.mono,
                  ),
                ),
              ],
            ),
            if (stdout.isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(
                'maidCafeActionStdout'.tr(),
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: 4),
              SizedBox(height: 120, child: AnsiLogView(text: stdout)),
            ],
            if (stderr.isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(
                'maidCafeActionStderr'.tr(),
                style: theme.textTheme.labelSmall?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
              ),
              const SizedBox(height: 4),
              SizedBox(height: 120, child: AnsiLogView(text: stderr)),
            ],
          ],
        ),
      ),
    );
  }
}

/// Full captured log for one audit entry: metadata, then the run's stdout
/// and stderr as recorded by the daemon.
class _MaidCafeAuditLogSheet extends StatelessWidget {
  const _MaidCafeAuditLogSheet({required this.entry});

  final MaidCafeAuditEntry entry;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final metadata = [
      entry.source,
      if (entry.invokedBy != null && entry.invokedBy!.isNotEmpty)
        entry.invokedBy!,
      'exit ${entry.exitCode}',
      '${entry.durationMs}ms',
      _formatAuditTime(entry.timestamp),
    ].join(' · ');
    return SheetScaffold(
      titleText: entry.label,
      heightFactor: 0.78,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(
          MaidKitSpace.lg,
          MaidKitSpace.xs,
          MaidKitSpace.lg,
          MaidKitSpace.lg,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              metadata,
              style: theme.textTheme.labelSmall?.copyWith(
                color: scheme.onSurfaceVariant,
                fontFamily: MaidKitFonts.mono,
              ),
            ),
            const SizedBox(height: MaidKitSpace.md),
            Expanded(
              child: entry.stdout.isEmpty && entry.stderr.isEmpty
                  ? MaidKitEmptyState(
                      icon: Symbols.terminal_rounded,
                      title: 'maidCafeAuditNoOutput'.tr(),
                      compact: true,
                    )
                  : Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (entry.stdout.isNotEmpty) ...[
                          Text(
                            'maidCafeActionStdout'.tr(),
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                          const SizedBox(height: 4),
                          Expanded(
                            child: AnsiLogView(
                              text: entry.stdout,
                              borderRadius: BorderRadius.circular(
                                MaidKitRadius.sm,
                              ),
                            ),
                          ),
                        ],
                        if (entry.stderr.isNotEmpty) ...[
                          const SizedBox(height: 8),
                          Text(
                            'maidCafeActionStderr'.tr(),
                            style: theme.textTheme.labelSmall?.copyWith(
                              color: scheme.onSurfaceVariant,
                            ),
                          ),
                          const SizedBox(height: 4),
                          Expanded(
                            child: AnsiLogView(
                              text: entry.stderr,
                              borderRadius: BorderRadius.circular(
                                MaidKitRadius.sm,
                              ),
                            ),
                          ),
                        ],
                      ],
                    ),
            ),
          ],
        ),
      ),
    );
  }
}

class _MaidCafeLogsSheet extends StatelessWidget {
  const _MaidCafeLogsSheet({required this.title, required this.load});

  final String title;
  final Future<String> Function() load;

  @override
  Widget build(BuildContext context) => SheetScaffold(
    titleText: title,
    heightFactor: 0.78,
    child: Padding(
      padding: const EdgeInsets.fromLTRB(
        MaidKitSpace.lg,
        MaidKitSpace.sm,
        MaidKitSpace.lg,
        MaidKitSpace.lg,
      ),
      child: FutureBuilder<String>(
        future: load(),
        builder: (context, snapshot) {
          if (snapshot.connectionState != ConnectionState.done) {
            return const Center(child: CircularProgressIndicator());
          }
          if (snapshot.hasError) {
            return MaidKitEmptyState(
              icon: Symbols.error_rounded,
              iconColor: Theme.of(context).colorScheme.error,
              title: title,
              description: '${snapshot.error}',
              compact: true,
            );
          }
          return AnsiLogView(
            text: snapshot.data ?? '',
            borderRadius: BorderRadius.circular(MaidKitRadius.sm),
          );
        },
      ),
    ),
  );
}

int? _cachedMaidCafePort(Server server) {
  final value = server.maidCafeDaemonUrl;
  if (value == null || value.isEmpty) return null;
  final port = Uri.tryParse(value)?.port;
  return port == null || port < maidCafeMinimumPort || port > 65535
      ? null
      : port;
}

/// Add/edit sheet for one alarm threshold. Cooldown is entered in minutes
/// and stored as seconds, matching the daemon's `cooldownSeconds` field.
class _AlarmEditorSheet extends StatefulWidget {
  const _AlarmEditorSheet({this.initial});

  final MaidCafeAlarmDefinition? initial;

  @override
  State<_AlarmEditorSheet> createState() => _AlarmEditorSheetState();
}

class _AlarmEditorSheetState extends State<_AlarmEditorSheet> {
  late final TextEditingController _thresholdController;
  late final TextEditingController _targetController;
  late final TextEditingController _cooldownController;
  late String _kind;
  String? _error;

  @override
  void initState() {
    super.initState();
    final initial = widget.initial;
    _kind = initial?.kind ?? 'cpu_percent';
    _thresholdController = TextEditingController(
      text: initial == null ? '80' : initial.threshold.toStringAsFixed(0),
    );
    _targetController = TextEditingController(text: initial?.target ?? '');
    _cooldownController = TextEditingController(
      text: initial == null ? '5' : '${initial.cooldownSeconds ~/ 60}',
    );
  }

  @override
  void dispose() {
    _thresholdController.dispose();
    _targetController.dispose();
    _cooldownController.dispose();
    super.dispose();
  }

  void _submit() {
    final threshold = double.tryParse(_thresholdController.text.trim()) ?? 0;
    final minutes = int.tryParse(_cooldownController.text.trim());
    if (_kind != 'container_down' && (threshold <= 0 || threshold > 100)) {
      setState(() => _error = 'maidCafeAlarmThresholdInvalid'.tr());
      return;
    }
    if (minutes == null || minutes <= 0) {
      setState(() => _error = 'maidCafeAlarmCooldownInvalid'.tr());
      return;
    }
    Navigator.pop(
      context,
      MaidCafeAlarmDefinition(
        kind: _kind,
        threshold: threshold,
        target: _targetController.text.trim(),
        cooldownSeconds: minutes * 60,
      ),
    );
  }

  @override
  Widget build(BuildContext context) => SizedBox(
    width: 560,
    child: SheetScaffold(
      titleText: widget.initial == null
          ? 'maidCafeAddAlarm'.tr()
          : 'maidCafeAlarms'.tr(),
      heightFactor: 0.5,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 24),
        children: [
          DropdownButtonFormField<String>(
            initialValue: _kind,
            decoration: InputDecoration(labelText: 'maidCafeAlarmKind'.tr()),
            items: const [
              DropdownMenuItem(value: 'cpu_percent', child: Text('CPU')),
              DropdownMenuItem(
                value: 'memory_used_percent',
                child: Text('Memory'),
              ),
              DropdownMenuItem(value: 'disk_used_percent', child: Text('Disk')),
              DropdownMenuItem(
                value: 'container_down',
                child: Text('Container down'),
              ),
            ],
            onChanged: (value) {
              if (value != null) setState(() => _kind = value);
            },
          ),
          const SizedBox(height: 12),
          if (_kind == 'container_down')
            TextField(
              controller: _targetController,
              decoration: InputDecoration(
                labelText: 'maidCafeAlarmTarget'.tr(),
                hintText: 'maidCafeAlarmTargetHint'.tr(),
              ),
            )
          else
            TextField(
              controller: _thresholdController,
              keyboardType: const TextInputType.numberWithOptions(
                decimal: true,
              ),
              decoration: InputDecoration(
                labelText: 'maidCafeThreshold'.tr(),
                errorText: _error,
              ),
            ),
          const SizedBox(height: 12),
          TextField(
            controller: _cooldownController,
            keyboardType: TextInputType.number,
            decoration: InputDecoration(
              labelText: 'maidCafeAlarmCooldown'.tr(),
              errorText: _error,
            ),
          ),
          const SizedBox(height: 24),
          Row(
            mainAxisAlignment: MainAxisAlignment.end,
            children: [
              TextButton(
                onPressed: () => Navigator.pop(context),
                child: Text('maidCafeCancel'.tr()),
              ),
              const SizedBox(width: 8),
              FilledButton(
                onPressed: _submit,
                child: Text('maidCafeSave'.tr()),
              ),
            ],
          ),
        ],
      ),
    ),
  );
}

class _AuditLoading extends StatelessWidget {
  const _AuditLoading();

  @override
  Widget build(BuildContext context) => Skeletonizer(
    enabled: true,
    child: Column(
      children: [
        for (var i = 0; i < 3; i++) ...[
          ListTile(
            contentPadding: EdgeInsets.zero,
            leading: const Icon(Symbols.receipt_long),
            title: Text(i == 0 ? 'deploy-action' : 'health-check'),
            subtitle: const Text('2026-08-21 12:00 · completed'),
            trailing: const Icon(Symbols.chevron_right),
          ),
          if (i < 2) const SizedBox(height: MaidKitSpace.xxs),
        ],
      ],
    ),
  );
}
