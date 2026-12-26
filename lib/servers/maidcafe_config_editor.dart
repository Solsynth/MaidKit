import 'dart:async';

import 'package:easy_localization/easy_localization.dart';
import 'package:flutter/material.dart' as flutter;
import 'package:flutter_code_editor/flutter_code_editor.dart';
import 'package:highlight/languages/ini.dart' as ini;
import 'package:island_ui_foundation/island_ui_foundation.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/theme.dart';

import 'maidcafe_config.dart';
import 'maidcafe_install.dart';
import 'maidcafe_priv.dart';
import 'structured_document.dart';

/// Structured daemon configuration editor. It edits a full model of the
/// daemon's `[daemon]` configuration while the raw editor remains available
/// for any field (including fields introduced by newer daemon versions).
class MaidCafeConfigEditor extends StatefulWidget {
  const MaidCafeConfigEditor({
    super.key,
    required this.config,
    required this.busy,
    required this.onSave,
    required this.onEditRaw,
    this.extraSection,
  });

  final MaidCafeDaemonConfig config;
  final bool busy;
  final Future<void> Function(MaidCafeDaemonConfig config) onSave;
  final VoidCallback onEditRaw;
  final Widget? extraSection;

  @override
  State<MaidCafeConfigEditor> createState() => _MaidCafeConfigEditorState();
}

class _MaidCafeConfigEditorState extends State<MaidCafeConfigEditor> {
  static const _wideLayoutBreakpoint = 1120.0;

  late final MaidCafeDaemonConfig _draft;
  final Map<String, TextEditingController> _controllers = {};
  final Set<String> _revealedSecrets = {};
  String? _error;

  @override
  void initState() {
    super.initState();
    _draft = widget.config.clone();
  }

  @override
  void dispose() {
    for (final controller in _controllers.values) {
      controller.dispose();
    }
    super.dispose();
  }

  TextEditingController _controller(String key, String initial) =>
      _controllers.putIfAbsent(key, () => TextEditingController(text: initial));

  void _refresh() {
    if (mounted) setState(() {});
  }

  Future<void> _save() async {
    if (widget.busy) return;
    final draft = _draft.clone();
    final portText = _controllers['port']?.text.trim() ?? '${draft.port}';
    final port = int.tryParse(portText);
    if (port == null || port < 1024 || port > 65535) {
      setState(() => _error = 'maidCafePortInvalid'.tr());
      return;
    }
    draft.port = port;
    draft.maxBodyBytes =
        int.tryParse(_controllers['maxBodyBytes']?.text.trim() ?? '') ??
        draft.maxBodyBytes;
    draft.maxConcurrentRuns =
        int.tryParse(_controllers['maxConcurrentRuns']?.text.trim() ?? '') ??
        draft.maxConcurrentRuns;
    draft.processesLimit =
        int.tryParse(_controllers['processesLimit']?.text.trim() ?? '') ??
        draft.processesLimit;
    draft.metricsRetentionDays =
        int.tryParse(_controllers['metricsRetentionDays']?.text.trim() ?? '') ??
        draft.metricsRetentionDays;
    draft.logsUploadBatchLines =
        int.tryParse(_controllers['logsUploadBatchLines']?.text.trim() ?? '') ??
        draft.logsUploadBatchLines;
    for (final (key, target) in <(String, void Function(int))>[
      ('terminalMaxSessions', (v) => draft.terminal.maxSessions = v),
      ('filesMaxReadBytes', (v) => draft.files.maxReadBytes = v),
      ('filesMaxWriteBytes', (v) => draft.files.maxWriteBytes = v),
      ('filesMaxListEntries', (v) => draft.files.maxListEntries = v),
      ('composeScanDepth', (v) => draft.compose.scanDepth = v),
    ]) {
      final parsed = int.tryParse(_controllers[key]?.text.trim() ?? '');
      if (parsed != null) target(parsed);
    }
    setState(() => _error = null);
    try {
      await widget.onSave(draft);
    } catch (error) {
      if (mounted) setState(() => _error = error.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Expanded(
          child: LayoutBuilder(
            builder: (context, constraints) {
              final wide = constraints.maxWidth >= _wideLayoutBreakpoint;
              final sections = <Widget>[
                _section(
                  context,
                  title: 'maidCafeGroupIdentity'.tr(),
                  icon: Symbols.badge,
                  description: 'maidCafeGroupIdentityDescription'.tr(),
                  initiallyExpanded: true,
                  children: [
                    _textField(
                      keyName: 'id',
                      controller: _controller('id', _draft.id),
                      label: 'maidCafeDaemonId'.tr(),
                      readOnly: true,
                      onChanged: (v) => _draft.id = v.trim(),
                    ),
                    _dropdown<String>(
                      keyName: 'transport',
                      label: 'maidCafeTransport'.tr(),
                      helper: 'maidCafeTransportHint'.tr(),
                      value: _draft.transport,
                      items: const ['http', 'stdio'],
                      labelOf: (v) => v.toUpperCase(),
                      onChanged: (v) {
                        _draft.transport = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'version',
                      controller: _controller('version', _draft.version),
                      label: 'maidCafeVersion'.tr(),
                      readOnly: true,
                      onChanged: (v) => _draft.version = v.trim(),
                    ),
                    _textField(
                      keyName: 'listenHost',
                      controller: _controller('listenHost', _draft.listenHost),
                      label: 'maidCafeListenHost'.tr(),
                      helper: 'maidCafeListenHostHint'.tr(),
                      onChanged: (v) => _draft.listenHost = v.trim(),
                    ),
                    _textField(
                      keyName: 'port',
                      controller: _controller('port', '${_draft.port}'),
                      label: 'maidCafePort'.tr(),
                      helper: 'maidCafePortHint'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) =>
                          _draft.port = int.tryParse(v) ?? _draft.port,
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupSecrets'.tr(),
                  icon: Symbols.key,
                  description: 'maidCafeGroupSecretsDescription'.tr(),
                  initiallyExpanded: true,
                  children: [
                    _textField(
                      keyName: 'cloudUrl',
                      controller: _controller('cloudUrl', _draft.cloudUrl),
                      label: 'maidCafeCloudUrl'.tr(),
                      helper: 'maidCafeCloudUrlFieldHint'.tr(),
                      onChanged: (v) => _draft.cloudUrl = v.trim(),
                    ),
                    _textField(
                      keyName: 'cloudSecret',
                      controller: _controller(
                        'cloudSecret',
                        _draft.cloudSecret,
                      ),
                      label: 'maidCafeCloudSecret'.tr(),
                      helper: 'maidCafeCloudSecretHint'.tr(),
                      obscureText: true,
                      onChanged: (v) => _draft.cloudSecret = v.trim(),
                    ),
                    _dropdown<String>(
                      keyName: 'cloudTransport',
                      label: 'maidCafeCloudTransport'.tr(),
                      helper: 'maidCafeCloudTransportHint'.tr(),
                      value: _draft.cloudTransport,
                      items: const ['auto', 'grpc', 'http'],
                      labelOf: (v) => switch (v) {
                        'auto' => 'maidCafeCloudTransportAuto'.tr(),
                        'grpc' => 'maidCafeCloudTransportGrpc'.tr(),
                        _ => 'maidCafeCloudTransportHttp'.tr(),
                      },
                      onChanged: (v) {
                        _draft.cloudTransport = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'metricsSecret',
                      controller: _controller(
                        'metricsSecret',
                        _draft.metricsSecret,
                      ),
                      label: 'maidCafeMetricsSecret'.tr(),
                      helper: 'maidCafeMetricsSecretHint'.tr(),
                      obscureText: true,
                      canGenerate: true,
                      onChanged: (v) => _draft.metricsSecret = v.trim(),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupRuntime'.tr(),
                  icon: Symbols.tune,
                  description: 'maidCafeGroupRuntimeDescription'.tr(),
                  initiallyExpanded: true,
                  children: [
                    _textField(
                      keyName: 'metricsInterval',
                      controller: _controller(
                        'metricsInterval',
                        _draft.metricsInterval,
                      ),
                      label: 'maidCafeMetricsInterval'.tr(),
                      onChanged: (v) => _draft.metricsInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'streamInterval',
                      controller: _controller(
                        'streamInterval',
                        _draft.streamInterval,
                      ),
                      label: 'maidCafeStreamInterval'.tr(),
                      onChanged: (v) => _draft.streamInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'containersInterval',
                      controller: _controller(
                        'containersInterval',
                        _draft.containersInterval,
                      ),
                      label: 'maidCafeContainersInterval'.tr(),
                      onChanged: (v) => _draft.containersInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'imagesInterval',
                      controller: _controller(
                        'imagesInterval',
                        _draft.imagesInterval,
                      ),
                      label: 'maidCafeImagesInterval'.tr(),
                      onChanged: (v) => _draft.imagesInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'processesInterval',
                      controller: _controller(
                        'processesInterval',
                        _draft.processesInterval,
                      ),
                      label: 'maidCafeProcessesInterval'.tr(),
                      onChanged: (v) => _draft.processesInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'systemdInterval',
                      controller: _controller(
                        'systemdInterval',
                        _draft.systemdInterval,
                      ),
                      label: 'maidCafeSystemdInterval'.tr(),
                      onChanged: (v) => _draft.systemdInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'runtimesInterval',
                      controller: _controller(
                        'runtimesInterval',
                        _draft.runtimesInterval,
                      ),
                      label: 'maidCafeRuntimesInterval'.tr(),
                      onChanged: (v) => _draft.runtimesInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'databaseMetricsInterval',
                      controller: _controller(
                        'databaseMetricsInterval',
                        _draft.databaseMetricsInterval,
                      ),
                      label: 'maidCafeDatabaseMetricsInterval'.tr(),
                      onChanged: (v) =>
                          _draft.databaseMetricsInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'logsInterval',
                      controller: _controller(
                        'logsInterval',
                        _draft.logsInterval,
                      ),
                      label: 'maidCafeLogsInterval'.tr(),
                      helper: 'maidCafeLogsIntervalHint'.tr(),
                      onChanged: (v) => _draft.logsInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'updateCheckInterval',
                      controller: _controller(
                        'updateCheckInterval',
                        _draft.updateCheckInterval,
                      ),
                      label: 'maidCafeUpdateCheckInterval'.tr(),
                      onChanged: (v) => _draft.updateCheckInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'processesLimit',
                      controller: _controller(
                        'processesLimit',
                        '${_draft.processesLimit}',
                      ),
                      label: 'maidCafeProcessesLimit'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.processesLimit =
                          int.tryParse(v) ?? _draft.processesLimit,
                    ),
                    _textField(
                      keyName: 'requestTimeout',
                      controller: _controller(
                        'requestTimeout',
                        _draft.requestTimeout,
                      ),
                      label: 'maidCafeRequestTimeout'.tr(),
                      onChanged: (v) => _draft.requestTimeout = v.trim(),
                    ),
                    _textField(
                      keyName: 'scriptTimeout',
                      controller: _controller(
                        'scriptTimeout',
                        _draft.scriptTimeout,
                      ),
                      label: 'maidCafeScriptTimeout'.tr(),
                      onChanged: (v) => _draft.scriptTimeout = v.trim(),
                    ),
                    _textField(
                      keyName: 'slowOpTimeout',
                      controller: _controller(
                        'slowOpTimeout',
                        _draft.slowOpTimeout,
                      ),
                      label: 'maidCafeSlowOpTimeout'.tr(),
                      helper: 'maidCafeSlowOpTimeoutHint'.tr(),
                      onChanged: (v) => _draft.slowOpTimeout = v.trim(),
                    ),
                    _textField(
                      keyName: 'maxBodyBytes',
                      controller: _controller(
                        'maxBodyBytes',
                        '${_draft.maxBodyBytes}',
                      ),
                      label: 'maidCafeMaxBodyBytes'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.maxBodyBytes =
                          int.tryParse(v) ?? _draft.maxBodyBytes,
                    ),
                    _textField(
                      keyName: 'maxConcurrentRuns',
                      controller: _controller(
                        'maxConcurrentRuns',
                        '${_draft.maxConcurrentRuns}',
                      ),
                      label: 'maidCafeMaxConcurrentRuns'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.maxConcurrentRuns =
                          int.tryParse(v) ?? _draft.maxConcurrentRuns,
                    ),
                    _textField(
                      keyName: 'metricsRetentionDays',
                      controller: _controller(
                        'metricsRetentionDays',
                        '${_draft.metricsRetentionDays}',
                      ),
                      label: 'maidCafeMetricsRetentionDays'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.metricsRetentionDays =
                          int.tryParse(v) ?? _draft.metricsRetentionDays,
                    ),
                    _listField(
                      key: 'runtimes',
                      title: 'maidCafeRuntimes'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.runtimes,
                      onChanged: (values) {
                        _draft.runtimes = values;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'watchedProcesses',
                      title: 'maidCafeWatchedProcesses'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.watchedProcesses,
                      onChanged: (values) {
                        _draft.watchedProcesses = values;
                        _refresh();
                      },
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupUploads'.tr(),
                  icon: Symbols.cloud_upload,
                  description: 'maidCafeGroupUploadsDescription'.tr(),
                  children: [
                    _switchField(
                      'logsUploadEnabled',
                      title: 'maidCafeLogsUploadEnabled'.tr(),
                      value: _draft.logsUploadEnabled,
                      onChanged: (v) {
                        _draft.logsUploadEnabled = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'logsUploadInterval',
                      controller: _controller(
                        'logsUploadInterval',
                        _draft.logsUploadInterval,
                      ),
                      label: 'maidCafeLogsUploadInterval'.tr(),
                      onChanged: (v) => _draft.logsUploadInterval = v.trim(),
                    ),
                    _textField(
                      keyName: 'logsUploadBatchLines',
                      controller: _controller(
                        'logsUploadBatchLines',
                        '${_draft.logsUploadBatchLines}',
                      ),
                      label: 'maidCafeLogsUploadBatchLines'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.logsUploadBatchLines =
                          int.tryParse(v) ?? _draft.logsUploadBatchLines,
                    ),
                    _textField(
                      keyName: 'logsUploadMinLevel',
                      controller: _controller(
                        'logsUploadMinLevel',
                        _draft.logsUploadMinLevel,
                      ),
                      label: 'maidCafeLogsUploadMinLevel'.tr(),
                      onChanged: (v) => _draft.logsUploadMinLevel = v.trim(),
                    ),
                    _switchField(
                      'statusUploadEnabled',
                      title: 'maidCafeStatusUploadEnabled'.tr(),
                      value: _draft.statusUploadEnabled,
                      onChanged: (v) {
                        _draft.statusUploadEnabled = v;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'managedContainers',
                      title: 'maidCafeManagedContainers'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.managedContainers,
                      onChanged: (values) {
                        _draft.managedContainers = values;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'managedComposes',
                      title: 'maidCafeManagedComposes'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.managedComposes,
                      onChanged: (values) {
                        _draft.managedComposes = values;
                        _refresh();
                      },
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupTerminal'.tr(),
                  icon: Symbols.terminal,
                  description: 'maidCafeGroupTerminalDescription'.tr(),
                  initiallyExpanded: true,
                  children: [
                    _switchField(
                      'terminalEnabled',
                      title: 'maidCafeTerminalEnabled'.tr(),
                      subtitle: 'maidCafeTerminalEnabledHint'.tr(),
                      value: _draft.terminal.enabled,
                      onChanged: (v) {
                        _draft.terminal.enabled = v;
                        _refresh();
                      },
                    ),
                    _switchField(
                      'terminalRelayEnabled',
                      title: 'maidCafeTerminalRelay'.tr(),
                      subtitle: 'maidCafeTerminalRelayHint'.tr(),
                      value: _draft.terminal.relayEnabled,
                      onChanged: (v) {
                        _draft.terminal.relayEnabled = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'terminalSecret',
                      controller: _controller(
                        'terminalSecret',
                        _draft.terminal.secret,
                      ),
                      label: 'maidCafeTerminalSecret'.tr(),
                      helper: 'maidCafeTerminalSecretHint'.tr(),
                      obscureText: true,
                      canGenerate: true,
                      onChanged: (v) => _draft.terminal.secret = v.trim(),
                    ),
                    _listField(
                      key: 'terminalShells',
                      title: 'maidCafeTerminalShells'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.terminal.shells,
                      onChanged: (values) {
                        _draft.terminal.shells = values;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'terminalUsers',
                      title: 'maidCafeTerminalUsers'.tr(),
                      hint: 'maidCafeTerminalUsersHint'.tr(),
                      values: _draft.terminal.users,
                      onChanged: (values) {
                        _draft.terminal.users = values;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'terminalOrigins',
                      title: 'maidCafeTerminalOrigins'.tr(),
                      hint: 'maidCafeTerminalOriginsHint'.tr(),
                      values: _draft.terminal.allowedOrigins,
                      onChanged: (values) {
                        _draft.terminal.allowedOrigins = values;
                        _refresh();
                      },
                    ),
                    _listField(
                      key: 'terminalEnv',
                      title: 'maidCafeTerminalEnv'.tr(),
                      hint: 'KEY=VALUE',
                      values: _draft.terminal.env,
                      onChanged: (values) {
                        _draft.terminal.env = values;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'terminalCwd',
                      controller: _controller(
                        'terminalCwd',
                        _draft.terminal.cwd,
                      ),
                      label: 'maidCafeTerminalCwd'.tr(),
                      onChanged: (v) => _draft.terminal.cwd = v.trim(),
                    ),
                    _switchField(
                      'terminalAllowRemote',
                      title: 'maidCafeTerminalAllowRemote'.tr(),
                      value: _draft.terminal.allowRemote,
                      onChanged: (v) {
                        _draft.terminal.allowRemote = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'terminalMaxSessions',
                      controller: _controller(
                        'terminalMaxSessions',
                        '${_draft.terminal.maxSessions}',
                      ),
                      label: 'maidCafeTerminalMaxSessions'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.terminal.maxSessions =
                          int.tryParse(v) ?? _draft.terminal.maxSessions,
                    ),
                    _textField(
                      keyName: 'terminalIdleTimeout',
                      controller: _controller(
                        'terminalIdleTimeout',
                        _draft.terminal.idleTimeout,
                      ),
                      label: 'maidCafeTerminalIdleTimeout'.tr(),
                      onChanged: (v) => _draft.terminal.idleTimeout = v.trim(),
                    ),
                    _textField(
                      keyName: 'terminalMaxLifetime',
                      controller: _controller(
                        'terminalMaxLifetime',
                        _draft.terminal.maxLifetime,
                      ),
                      label: 'maidCafeTerminalMaxLifetime'.tr(),
                      onChanged: (v) => _draft.terminal.maxLifetime = v.trim(),
                    ),
                    _listField(
                      key: 'terminalRelayUsers',
                      title: 'maidCafeTerminalRelayUsers'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.terminal.relayUsers,
                      onChanged: (values) {
                        _draft.terminal.relayUsers = values;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'terminalRelayPollWait',
                      controller: _controller(
                        'terminalRelayPollWait',
                        _draft.terminal.relayPollWait,
                      ),
                      label: 'maidCafeTerminalRelayPollWait'.tr(),
                      onChanged: (v) =>
                          _draft.terminal.relayPollWait = v.trim(),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupFiles'.tr(),
                  icon: Symbols.folder_open,
                  description: 'maidCafeGroupFilesDescription'.tr(),
                  children: [
                    _switchField(
                      'filesEnabled',
                      title: 'maidCafeFilesEnabled'.tr(),
                      value: _draft.files.enabled,
                      onChanged: (v) {
                        _draft.files.enabled = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'filesSecret',
                      controller: _controller(
                        'filesSecret',
                        _draft.files.secret,
                      ),
                      label: 'maidCafeFilesSecret'.tr(),
                      helper: 'maidCafeFilesSecretHint'.tr(),
                      obscureText: true,
                      canGenerate: true,
                      onChanged: (v) => _draft.files.secret = v.trim(),
                    ),
                    _switchField(
                      'filesAllowWrite',
                      title: 'maidCafeFilesAllowWrite'.tr(),
                      value: _draft.files.allowWrite,
                      onChanged: (v) {
                        _draft.files.allowWrite = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'filesMaxReadBytes',
                      controller: _controller(
                        'filesMaxReadBytes',
                        '${_draft.files.maxReadBytes}',
                      ),
                      label: 'maidCafeFilesMaxReadBytes'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.files.maxReadBytes =
                          int.tryParse(v) ?? _draft.files.maxReadBytes,
                    ),
                    _textField(
                      keyName: 'filesMaxWriteBytes',
                      controller: _controller(
                        'filesMaxWriteBytes',
                        '${_draft.files.maxWriteBytes}',
                      ),
                      label: 'maidCafeFilesMaxWriteBytes'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.files.maxWriteBytes =
                          int.tryParse(v) ?? _draft.files.maxWriteBytes,
                    ),
                    _textField(
                      keyName: 'filesMaxListEntries',
                      controller: _controller(
                        'filesMaxListEntries',
                        '${_draft.files.maxListEntries}',
                      ),
                      label: 'maidCafeFilesMaxListEntries'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.files.maxListEntries =
                          int.tryParse(v) ?? _draft.files.maxListEntries,
                    ),
                    Text(
                      'maidCafeFilesRootsEditedInTab'.tr(),
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: scheme.onSurfaceVariant,
                      ),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupPrivileged'.tr(),
                  icon: Symbols.admin_panel_settings,
                  description: 'maidCafeGroupPrivilegedDescription'.tr(),
                  children: [
                    _textField(
                      keyName: 'privHelper',
                      controller: _controller('privHelper', _draft.priv.helper),
                      label: 'maidCafePrivHelper'.tr(),
                      onChanged: (v) {
                        _draft.priv = MaidCafePrivSection(
                          helper: v.trim(),
                          systemd: _draft.priv.systemd,
                          packages: _draft.priv.packages,
                          firewall: _draft.priv.firewall,
                        );
                      },
                    ),
                    _switchField(
                      'privSystemd',
                      title: 'maidCafePrivSystemd'.tr(),
                      value: _draft.priv.systemd,
                      onChanged: (v) {
                        _draft.priv = MaidCafePrivSection(
                          helper: _draft.priv.helper,
                          systemd: v,
                          packages: _draft.priv.packages,
                          firewall: _draft.priv.firewall,
                        );
                        _refresh();
                      },
                    ),
                    _switchField(
                      'privPackages',
                      title: 'maidCafePrivPackages'.tr(),
                      value: _draft.priv.packages,
                      onChanged: (v) {
                        _draft.priv = MaidCafePrivSection(
                          helper: _draft.priv.helper,
                          systemd: _draft.priv.systemd,
                          packages: v,
                          firewall: _draft.priv.firewall,
                        );
                        _refresh();
                      },
                    ),
                    _switchField(
                      'privFirewall',
                      title: 'maidCafePrivFirewall'.tr(),
                      value: _draft.priv.firewall,
                      onChanged: (v) {
                        _draft.priv = MaidCafePrivSection(
                          helper: _draft.priv.helper,
                          systemd: _draft.priv.systemd,
                          packages: _draft.priv.packages,
                          firewall: v,
                        );
                        _refresh();
                      },
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupAgent'.tr(),
                  icon: Symbols.smart_toy,
                  description: 'maidCafeGroupAgentDescription'.tr(),
                  children: [
                    _switchField(
                      'agentEnabled',
                      title: 'maidCafeAgentEnabled'.tr(),
                      subtitle: 'maidCafeAgentEnabledHint'.tr(),
                      value: _draft.agent.enabled,
                      onChanged: (v) {
                        _draft.agent.enabled = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'agentSecret',
                      controller: _controller(
                        'agentSecret',
                        _draft.agent.secret,
                      ),
                      label: 'maidCafeAgentSecret'.tr(),
                      helper: 'maidCafeAgentSecretHint'.tr(),
                      obscureText: true,
                      canGenerate: true,
                      onChanged: (v) => _draft.agent.secret = v.trim(),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupCompose'.tr(),
                  icon: Symbols.layers,
                  description: 'maidCafeGroupComposeDescription'.tr(),
                  children: [
                    _textField(
                      keyName: 'composeStacksPath',
                      controller: _controller(
                        'composeStacksPath',
                        _draft.compose.stacksPath,
                      ),
                      label: 'maidCafeComposeStacksPath'.tr(),
                      onChanged: (v) => _draft.compose.stacksPath = v.trim(),
                    ),
                    _listField(
                      key: 'composeScanRoots',
                      title: 'maidCafeComposeScanRoots'.tr(),
                      hint: 'maidCafeListAddHint'.tr(),
                      values: _draft.compose.scanRoots,
                      onChanged: (values) {
                        _draft.compose.scanRoots = values;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'composeScanDepth',
                      controller: _controller(
                        'composeScanDepth',
                        '${_draft.compose.scanDepth}',
                      ),
                      label: 'maidCafeComposeScanDepth'.tr(),
                      keyboardType: TextInputType.number,
                      onChanged: (v) => _draft.compose.scanDepth =
                          int.tryParse(v) ?? _draft.compose.scanDepth,
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupAutoUpdate'.tr(),
                  icon: Symbols.system_update_alt,
                  description: 'maidCafeGroupAutoUpdateDescription'.tr(),
                  children: [
                    _switchField(
                      'autoUpdateEnabled',
                      title: 'maidCafeAutoUpdateEnabled'.tr(),
                      value: _draft.autoUpdate.enabled,
                      onChanged: (v) {
                        _draft.autoUpdate.enabled = v;
                        _refresh();
                      },
                    ),
                    _textField(
                      keyName: 'autoUpdateChannel',
                      controller: _controller(
                        'autoUpdateChannel',
                        _draft.autoUpdate.channel,
                      ),
                      label: 'maidCafeAutoUpdateChannel'.tr(),
                      onChanged: (v) => _draft.autoUpdate.channel = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateInterval',
                      controller: _controller(
                        'autoUpdateInterval',
                        _draft.autoUpdate.interval,
                      ),
                      label: 'maidCafeAutoUpdateInterval'.tr(),
                      onChanged: (v) => _draft.autoUpdate.interval = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateDistributionApi',
                      controller: _controller(
                        'autoUpdateDistributionApi',
                        _draft.autoUpdate.distributionApi,
                      ),
                      label: 'maidCafeAutoUpdateDistributionApi'.tr(),
                      onChanged: (v) =>
                          _draft.autoUpdate.distributionApi = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateProductId',
                      controller: _controller(
                        'autoUpdateProductId',
                        _draft.autoUpdate.productId,
                      ),
                      label: 'maidCafeAutoUpdateProductId'.tr(),
                      onChanged: (v) => _draft.autoUpdate.productId = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateProfile',
                      controller: _controller(
                        'autoUpdateProfile',
                        _draft.autoUpdate.profile,
                      ),
                      label: 'maidCafeAutoUpdateProfile'.tr(),
                      onChanged: (v) => _draft.autoUpdate.profile = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateBinaryPath',
                      controller: _controller(
                        'autoUpdateBinaryPath',
                        _draft.autoUpdate.binaryPath,
                      ),
                      label: 'maidCafeAutoUpdateBinaryPath'.tr(),
                      onChanged: (v) => _draft.autoUpdate.binaryPath = v.trim(),
                    ),
                    _textField(
                      keyName: 'autoUpdateStateFile',
                      controller: _controller(
                        'autoUpdateStateFile',
                        _draft.autoUpdate.stateFile,
                      ),
                      label: 'maidCafeAutoUpdateStateFile'.tr(),
                      onChanged: (v) => _draft.autoUpdate.stateFile = v.trim(),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupStorage'.tr(),
                  icon: Symbols.storage,
                  description: 'maidCafeGroupStorageDescription'.tr(),
                  children: [
                    _textField(
                      keyName: 'actionsDir',
                      controller: _controller('actionsDir', _draft.actionsDir),
                      label: 'maidCafeActionsDir'.tr(),
                      onChanged: (v) => _draft.actionsDir = v.trim(),
                    ),
                    _textField(
                      keyName: 'alarmsDir',
                      controller: _controller('alarmsDir', _draft.alarmsDir),
                      label: 'maidCafeAlarmsDir'.tr(),
                      onChanged: (v) => _draft.alarmsDir = v.trim(),
                    ),
                    _textField(
                      keyName: 'jobsDir',
                      controller: _controller('jobsDir', _draft.jobsDir),
                      label: 'maidCafeJobsDir'.tr(),
                      onChanged: (v) => _draft.jobsDir = v.trim(),
                    ),
                    _textField(
                      keyName: 'logsDir',
                      controller: _controller('logsDir', _draft.logsDir),
                      label: 'maidCafeLogsDir'.tr(),
                      onChanged: (v) => _draft.logsDir = v.trim(),
                    ),
                    _textField(
                      keyName: 'logAlertsDir',
                      controller: _controller(
                        'logAlertsDir',
                        _draft.logAlertsDir,
                      ),
                      label: 'maidCafeLogAlertsDir'.tr(),
                      onChanged: (v) => _draft.logAlertsDir = v.trim(),
                    ),
                    _textField(
                      keyName: 'auditPath',
                      controller: _controller('auditPath', _draft.auditPath),
                      label: 'maidCafeAuditPath'.tr(),
                      onChanged: (v) => _draft.auditPath = v.trim(),
                    ),
                    _textField(
                      keyName: 'metricsHistoryPath',
                      controller: _controller(
                        'metricsHistoryPath',
                        _draft.metricsHistoryPath,
                      ),
                      label: 'maidCafeMetricsHistoryPath'.tr(),
                      onChanged: (v) => _draft.metricsHistoryPath = v.trim(),
                    ),
                    _textField(
                      keyName: 'watchedProcessesFile',
                      controller: _controller(
                        'watchedProcessesFile',
                        _draft.watchedProcessesFile,
                      ),
                      label: 'maidCafeWatchedProcessesFile'.tr(),
                      onChanged: (v) => _draft.watchedProcessesFile = v.trim(),
                    ),
                  ],
                ),
                _section(
                  context,
                  title: 'maidCafeGroupCloudGrpc'.tr(),
                  icon: Symbols.dns,
                  description: 'maidCafeGroupCloudGrpcDescription'.tr(),
                  children: [
                    _textField(
                      keyName: 'cloudGrpcUrl',
                      controller: _controller(
                        'cloudGrpcUrl',
                        _draft.cloudGrpcUrl,
                      ),
                      label: 'maidCafeCloudGrpcUrl'.tr(),
                      helper: 'maidCafeCloudGrpcUrlHint'.tr(),
                      onChanged: (v) => _draft.cloudGrpcUrl = v.trim(),
                    ),
                    _textField(
                      keyName: 'cloudGrpcCaFile',
                      controller: _controller(
                        'cloudGrpcCaFile',
                        _draft.cloudGrpcCaFile,
                      ),
                      label: 'maidCafeCloudGrpcCaFile'.tr(),
                      helper: 'maidCafeCloudGrpcCaFileHint'.tr(),
                      onChanged: (v) => _draft.cloudGrpcCaFile = v.trim(),
                    ),
                    _textField(
                      keyName: 'cloudGrpcServerName',
                      controller: _controller(
                        'cloudGrpcServerName',
                        _draft.cloudGrpcServerName,
                      ),
                      label: 'maidCafeCloudGrpcServerName'.tr(),
                      helper: 'maidCafeCloudGrpcServerNameHint'.tr(),
                      onChanged: (v) => _draft.cloudGrpcServerName = v.trim(),
                    ),
                    _switchField(
                      'cloudGrpcTls',
                      title: 'maidCafeCloudGrpcTls'.tr(),
                      subtitle: 'maidCafeCloudGrpcTlsHint'.tr(),
                      value: _draft.cloudGrpcTls,
                      onChanged: (v) {
                        _draft.cloudGrpcTls = v;
                        _refresh();
                      },
                    ),
                  ],
                ),
              ];
              return ListView(
                padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
                children: [
                  _configHeader(context),
                  if (_error != null) ...[
                    const SizedBox(height: 12),
                    _InlineError(message: _error!),
                  ],
                  const SizedBox(height: 12),
                  if (widget.extraSection != null) ...[
                    widget.extraSection!,
                    const SizedBox(height: 12),
                  ],
                  if (wide)
                    _twoColumnSections(sections)
                  else
                    Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: sections,
                    ),
                  const SizedBox(height: 8),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: OutlinedButton.icon(
                      onPressed: widget.busy ? null : widget.onEditRaw,
                      icon: const Icon(Symbols.code),
                      label: Text('maidCafeEditRawConfig'.tr()),
                    ),
                  ),
                ],
              );
            },
          ),
        ),
        _footer(context),
      ],
    );
  }

  Widget _configHeader(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Container(
      padding: const EdgeInsets.all(MaidKitSpace.lg),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerHigh,
        borderRadius: MaidKitRadius.cardRadius,
      ),
      child: Wrap(
        spacing: 12,
        runSpacing: 12,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Icon(Symbols.tune, color: scheme.primary),
          Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'maidCafeConfigOverviewTitle'.tr(),
                style: theme.textTheme.titleMedium,
              ),
              if (_draft.id.isNotEmpty)
                Text(
                  _draft.id,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                ),
            ],
          ),
          ActionChip(
            avatar: const Icon(Symbols.code, size: 16),
            label: Text('maidCafeEditRawConfig'.tr()),
            onPressed: widget.busy ? null : widget.onEditRaw,
          ),
        ],
      ),
    );
  }

  Widget _section(
    BuildContext context, {
    required String title,
    required IconData icon,
    required List<Widget> children,
    String? description,
    bool initiallyExpanded = false,
  }) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return _SectionWeight(
      initiallyExpanded ? children.length + 4 : 1,
      Padding(
        padding: const EdgeInsets.only(bottom: MaidKitSpace.md),
        child: Card(
          margin: EdgeInsets.zero,
          child: ExpansionTile(
            initiallyExpanded: initiallyExpanded,
            shape: const Border(),
            collapsedShape: const Border(),
            tilePadding: const EdgeInsets.symmetric(horizontal: 16),
            childrenPadding: const EdgeInsets.fromLTRB(16, 12, 16, 16),
            leading: Icon(icon, color: scheme.primary),
            title: Text(title),
            subtitle: description == null
                ? null
                : Text(
                    description,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
            children: [_fieldGrid(context, children)],
          ),
        ),
      ),
    );
  }

  Widget _twoColumnSections(List<Widget> sections) {
    final left = <Widget>[];
    final right = <Widget>[];
    var leftWeight = 0;
    var rightWeight = 0;
    for (final section in sections) {
      final weight = section is _SectionWeight ? section.weight : 1;
      if (leftWeight <= rightWeight) {
        left.add(section);
        leftWeight += weight;
      } else {
        right.add(section);
        rightWeight += weight;
      }
    }
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: left,
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: right,
          ),
        ),
      ],
    );
  }

  Widget _fieldGrid(BuildContext context, List<Widget> fields) {
    return LayoutBuilder(
      builder: (context, constraints) {
        final width = constraints.maxWidth;
        final columns = width >= 840 ? 3 : (width >= 520 ? 2 : 1);
        final rows = <Widget>[];
        for (var start = 0; start < fields.length; start += columns) {
          final count = (fields.length - start).clamp(0, columns);
          final isLastRow = start + columns >= fields.length;
          rows.add(
            Padding(
              padding: EdgeInsets.only(bottom: isLastRow ? 0 : 16),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  for (var i = 0; i < columns; i++) ...[
                    if (i > 0) const SizedBox(width: 12),
                    Expanded(
                      child: i < count
                          ? fields[start + i]
                          : const SizedBox.shrink(),
                    ),
                  ],
                ],
              ),
            ),
          );
        }
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: rows,
        );
      },
    );
  }

  Widget _textField({
    required String keyName,
    required TextEditingController controller,
    required String label,
    required ValueChanged<String> onChanged,
    String? helper,
    bool readOnly = false,
    bool obscureText = false,
    bool canGenerate = false,
    TextInputType? keyboardType,
    int? maxLines,
  }) {
    final revealed = _revealedSecrets.contains(keyName);
    final effectiveObscure = obscureText && !revealed;
    Widget? suffixIcon;
    if (obscureText || canGenerate) {
      suffixIcon = Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (obscureText)
            IconButton(
              key: ValueKey('toggle-$keyName'),
              tooltip: (revealed ? 'maidCafeHideSecret' : 'maidCafeShowSecret')
                  .tr(),
              icon: Icon(
                revealed ? Symbols.visibility_off : Symbols.visibility,
                size: 18,
              ),
              onPressed: () {
                setState(() {
                  if (revealed) {
                    _revealedSecrets.remove(keyName);
                  } else {
                    _revealedSecrets.add(keyName);
                  }
                });
              },
            ),
          if (canGenerate)
            IconButton(
              key: ValueKey('generate-$keyName'),
              tooltip: 'maidCafeGenerateSecret'.tr(),
              icon: const Icon(Symbols.casino, size: 18),
              onPressed: widget.busy
                  ? null
                  : () {
                      final secret = generateMaidCafeApiSecret();
                      controller.text = secret;
                      onChanged(secret);
                      setState(() => _revealedSecrets.add(keyName));
                    },
            ),
        ],
      );
    }
    return TextField(
      key: ValueKey('field-$keyName'),
      controller: controller,
      enabled: !widget.busy,
      readOnly: readOnly,
      obscureText: effectiveObscure,
      keyboardType: keyboardType,
      maxLines: obscureText ? 1 : maxLines,
      onChanged: onChanged,
      decoration: InputDecoration(
        labelText: label,
        helperText: helper,
        helperMaxLines: 3,
        suffixIcon: suffixIcon,
      ),
    );
  }

  Widget _dropdown<T>({
    required String keyName,
    required String label,
    required T value,
    required List<T> items,
    required String Function(T) labelOf,
    required ValueChanged<T> onChanged,
    String? helper,
  }) {
    return DropdownButtonFormField<T>(
      key: ValueKey('$keyName-$value'),
      initialValue: value,
      isExpanded: true,
      decoration: InputDecoration(
        labelText: label,
        helperText: helper,
        helperMaxLines: 3,
      ),
      items: [
        for (final item in items)
          DropdownMenuItem(
            value: item,
            child: Text(labelOf(item), overflow: TextOverflow.ellipsis),
          ),
      ],
      onChanged: widget.busy
          ? null
          : (selected) {
              if (selected != null) onChanged(selected);
            },
    );
  }

  Widget _switchField(
    String keyName, {
    required String title,
    String? subtitle,
    required bool value,
    required ValueChanged<bool> onChanged,
  }) {
    return SwitchListTile(
      key: ValueKey('$keyName-$value'),
      contentPadding: EdgeInsets.zero,
      title: Text(title),
      subtitle: subtitle == null ? null : Text(subtitle),
      value: value,
      onChanged: widget.busy ? null : onChanged,
    );
  }

  Widget _listField({
    required String key,
    required String title,
    required String hint,
    required List<String> values,
    required ValueChanged<List<String>> onChanged,
  }) {
    return _ConfigListField(
      key: ValueKey('$key-${values.join('\u0000')}'),
      title: title,
      hint: hint,
      values: values,
      onChanged: onChanged,
    );
  }

  Widget _footer(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return DecoratedBox(
      decoration: BoxDecoration(
        border: Border(top: BorderSide(color: scheme.outlineVariant)),
      ),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
        child: Row(
          children: [
            Expanded(
              child: Text(
                'maidCafeConfigSaveHint'.tr(),
                style: Theme.of(context).textTheme.bodySmall
                    ?.copyWith(color: scheme.onSurfaceVariant),
              ),
            ),
            const SizedBox(width: 12),
            FilledButton.icon(
              onPressed: widget.busy ? null : () => unawaited(_save()),
              icon: const Icon(Symbols.save),
              label: Text('maidCafeSaveConfigButton'.tr()),
            ),
          ],
        ),
      ),
    );
  }
}

/// Carries the rough height weight used to balance the two-column layout.
class _SectionWeight extends StatelessWidget {
  const _SectionWeight(this.weight, this.child);

  final int weight;
  final Widget child;

  @override
  Widget build(BuildContext context) => child;
}

class _InlineError extends StatelessWidget {
  const _InlineError({required this.message});
  final String message;
  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: scheme.errorContainer,
        borderRadius: MaidKitRadius.controlRadius,
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(Symbols.error_outline, color: scheme.onErrorContainer),
          const SizedBox(width: 8),
          Expanded(
            child: SelectableText(
              message,
              style: TextStyle(color: scheme.onErrorContainer),
            ),
          ),
        ],
      ),
    );
  }
}

class _ConfigListField extends StatefulWidget {
  const _ConfigListField({
    super.key,
    required this.title,
    required this.hint,
    required this.values,
    required this.onChanged,
  });

  final String title;
  final String hint;
  final List<String> values;
  final ValueChanged<List<String>> onChanged;

  @override
  State<_ConfigListField> createState() => _ConfigListFieldState();
}

class _ConfigListFieldState extends State<_ConfigListField> {
  final TextEditingController _controller = TextEditingController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _add() {
    final value = _controller.text.trim();
    if (value.isEmpty || widget.values.contains(value)) return;
    _controller.clear();
    widget.onChanged([...widget.values, value]);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(widget.title, style: theme.textTheme.labelLarge),
        const SizedBox(height: 6),
        if (widget.values.isEmpty)
          Text(
            'maidCafeListEmpty'.tr(),
            style: theme.textTheme.bodySmall?.copyWith(
              color: scheme.onSurfaceVariant,
            ),
          )
        else
          Wrap(
            spacing: 6,
            runSpacing: 6,
            children: [
              for (final value in widget.values)
                InputChip(
                  label: Text(value),
                  onDeleted: () => widget.onChanged([
                    for (final item in widget.values)
                      if (item != value) item,
                  ]),
                ),
            ],
          ),
        const SizedBox(height: 8),
        Row(
          children: [
            Expanded(
              child: TextField(
                controller: _controller,
                decoration: InputDecoration(
                  hintText: widget.hint,
                  isDense: true,
                ),
                onSubmitted: (_) => _add(),
              ),
            ),
            IconButton(
              onPressed: _add,
              icon: const Icon(Symbols.add),
              tooltip: 'maidCafeListAdd'.tr(),
            ),
          ],
        ),
      ],
    );
  }
}

/// Opens the raw TOML editor. The whole file is edited as text so fields a
/// newer daemon adds remain visible and editable even before this build models
/// them.
Future<void> showMaidCafeRawConfigEditor({
  required BuildContext context,
  required String location,
  required Future<String> Function() load,
  required Future<void> Function(String content, bool restart) apply,
}) {
  return showAttentionModal(
    id: 'maidcafe-raw-config-editor',
    replaceIfExists: true,
    barrierDismissible: false,
    builder: (context, dismiss) => _MaidCafeRawConfigEditor(
      location: location,
      load: load,
      apply: apply,
      dismiss: dismiss,
    ),
  );
}

class _MaidCafeRawConfigEditor extends StatefulWidget {
  const _MaidCafeRawConfigEditor({
    required this.location,
    required this.load,
    required this.apply,
    required this.dismiss,
  });

  final String location;
  final Future<String> Function() load;
  final Future<void> Function(String content, bool restart) apply;
  final VoidCallback dismiss;

  @override
  State<_MaidCafeRawConfigEditor> createState() =>
      _MaidCafeRawConfigEditorState();
}

class _MaidCafeRawConfigEditorState extends State<_MaidCafeRawConfigEditor> {
  late final CodeController _controller;
  var _loading = true;
  var _saving = false;
  String _savedText = '';
  String? _error;

  bool get _dirty => !_loading && _controller.text != _savedText;

  @override
  void initState() {
    super.initState();
    _controller = CodeController(language: ini.ini);
    unawaited(_load());
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final text = await widget.load();
      if (!mounted) return;
      setState(() {
        _controller.text = text;
        _savedText = text;
        _loading = false;
      });
    } catch (error) {
      if (!mounted) return;
      showMaidKitErrorAlert(error, title: 'maidCafeRawConfigLoadFailed'.tr());
      widget.dismiss();
    }
  }

  Future<void> _save({required bool restart}) async {
    if (_loading || _saving) return;
    final text = _controller.text;
    final issues = lintStructuredDocument(text, StructuredDocumentKind.toml);
    if (issues.isNotEmpty) {
      final issue = issues.first;
      setState(
        () => _error = 'maidCafeRawConfigInvalid'.tr(
          args: ['${issue.line + 1}', issue.message],
        ),
      );
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await widget.apply(text, restart);
      if (!mounted) return;
      setState(() {
        _saving = false;
        _savedText = text;
      });
      showStyledSnackBar(
        message: restart
            ? 'maidCafeRawConfigSavedRestarted'.tr()
            : 'maidCafeRawConfigSaved'.tr(),
        title: 'maidCafeRawConfigTitle'.tr(),
        icon: Symbols.check_circle,
        accentColor: Theme.of(context).colorScheme.primary,
      );
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = error.toString();
      });
      showStyledSnackBar(
        message: error.toString(),
        title: 'maidCafeRawConfigSaveFailed'.tr(),
        icon: Symbols.error,
        accentColor: Theme.of(context).colorScheme.error,
      );
    }
  }

  Future<void> _requestDismiss() async {
    if (_saving) return;
    if (_dirty) {
      final discard = await showMaidKitConfirmAlert(
        'maidCafeRawConfigDiscardBody'.tr(),
        'maidCafeRawConfigDiscardTitle'.tr(),
        isDanger: true,
      );
      if (!discard || !mounted) return;
    }
    widget.dismiss();
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return AttentionModalScaffold(
      titleText: 'maidCafeRawConfigTitle'.tr(),
      onDismiss: () => unawaited(_requestDismiss()),
      maxWidth: 1080,
      maxHeightFactor: 0.9,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(20, 4, 20, 20),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              widget.location,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
                fontFamily: MaidKitFonts.mono,
              ),
            ),
            const SizedBox(height: 4),
            Text(
              'maidCafeRawConfigHint'.tr(),
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
            if (_error != null) ...[
              const SizedBox(height: 10),
              _InlineError(message: _error!),
            ],
            const SizedBox(height: 12),
            Expanded(child: _buildEditor(context)),
            const SizedBox(height: 12),
            LayoutBuilder(
              builder: (context, constraints) {
                final status = Text(
                  _saving
                      ? 'maidCafeRawConfigSaving'.tr()
                      : _dirty
                      ? 'maidCafeRawConfigUnsaved'.tr()
                      : 'maidCafeRawConfigSavedState'.tr(),
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: scheme.onSurfaceVariant,
                  ),
                );
                final buttons = Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  alignment: WrapAlignment.end,
                  children: [
                    OutlinedButton(
                      onPressed: _saving
                          ? null
                          : () => unawaited(_requestDismiss()),
                      child: Text('commonClose'.tr()),
                    ),
                    OutlinedButton(
                      onPressed: _loading || _saving || !_dirty
                          ? null
                          : () => unawaited(_save(restart: false)),
                      child: Text('commonSave'.tr()),
                    ),
                    FilledButton.icon(
                      onPressed: _loading || _saving || !_dirty
                          ? null
                          : () => unawaited(_save(restart: true)),
                      icon: _saving
                          ? const SizedBox(
                              width: 16,
                              height: 16,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Symbols.restart_alt, size: 18),
                      label: Text('maidCafeRawConfigSaveRestart'.tr()),
                    ),
                  ],
                );
                if (constraints.maxWidth < 680) {
                  return Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [status, const SizedBox(height: 8), buttons],
                  );
                }
                return Row(
                  children: [
                    Expanded(child: status),
                    const SizedBox(width: 12),
                    Flexible(child: buttons),
                  ],
                );
              },
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildEditor(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    if (_loading) return const Center(child: CircularProgressIndicator());
    return flutter.Material(
      type: flutter.MaterialType.transparency,
      child: DecoratedBox(
        decoration: BoxDecoration(
          border: Border.all(color: scheme.outlineVariant),
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
        ),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(MaidKitRadius.sm),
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
              },
            ),
            child: CodeField(
              controller: _controller,
              expands: true,
              wrap: false,
              padding: const EdgeInsets.all(12),
              textStyle: const TextStyle(fontFamily: MaidKitFonts.mono),
              gutterStyle: GutterStyle(
                textStyle: TextStyle(color: scheme.onSurfaceVariant),
                showErrors: false,
                showFoldingHandles: false,
              ),
              onChanged: (_) => setState(() {}),
            ),
          ),
        ),
      ),
    );
  }
}
