import 'dart:async';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'maidagent_controller.dart';
import 'maidagent_local_daemon.dart';
import 'maidagent_providers.dart';

/// Settings card for the MaidCafe daemon running on this device.
///
/// Local coding agents (RPC, structured JSONL, ACP, PTY and tmux) are driven by
/// this daemon, so this is where the loopback URL and API secret live. When no
/// settings are saved yet, the card auto-fills from a local MaidCafe config
/// file when one can be found.
class MaidAgentLocalDaemonSection extends ConsumerStatefulWidget {
  const MaidAgentLocalDaemonSection({super.key});

  @override
  ConsumerState<MaidAgentLocalDaemonSection> createState() =>
      _MaidAgentLocalDaemonSectionState();
}

class _MaidAgentLocalDaemonSectionState
    extends ConsumerState<MaidAgentLocalDaemonSection> {
  final _url = TextEditingController();
  final _secret = TextEditingController();
  var _loaded = false;
  var _obscure = true;
  var _testing = false;
  String? _sourcePath;
  MaidAgentLocalDaemonTestResult? _result;
  String? _validationError;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    _url.dispose();
    _secret.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    final service = ref.read(maidAgentServiceProvider);
    MaidAgentLocalDaemonConfig config;
    try {
      config = await service.loadLocalDaemonConfig();
    } catch (error) {
      config = const MaidAgentLocalDaemonConfig();
      if (mounted) setState(() => _validationError = '$error');
    }
    if (!mounted) return;
    setState(() {
      _url.text = config.url;
      _secret.text = config.secret ?? '';
      _sourcePath = config.sourcePath;
      _loaded = true;
    });
    if (config.hasSecret) {
      unawaited(_testLocalDaemon(save: false));
    }
  }

  Future<void> _testLocalDaemon({required bool save}) async {
    if (_testing) return;
    setState(() {
      _testing = true;
      _validationError = null;
      _result = null;
    });
    try {
      final service = ref.read(maidAgentServiceProvider);
      final result = await service.testLocalDaemon(
        url: _url.text,
        secret: _secret.text,
        save: save,
      );
      if (!mounted) return;
      setState(() {
        _result = result;
        _testing = false;
        if (save && result.connected) _sourcePath = null;
      });
      if (save && result.ok) {
        unawaited(ref.read(maidAgentWorkspaceProvider.notifier).scan());
      }
    } catch (error) {
      if (!mounted) return;
      setState(() {
        _testing = false;
        _validationError = '$error';
      });
    }
  }

  Future<void> _importConfig() async {
    try {
      final picked = await FilePicker.pickFile(
        dialogTitle: 'settingsLocalMaidCafeAgentImport'.tr(),
        type: FileType.any,
      );
      final path = picked?.path;
      if (path == null || path.isEmpty) return;
      final text = await File(path).readAsString();
      final config = parseMaidAgentLocalDaemonConfigToml(
        text,
        sourcePath: path,
      );
      if (config == null) {
        if (!mounted) return;
        setState(
          () =>
              _validationError = 'settingsLocalMaidCafeAgentImportInvalid'.tr(),
        );
        return;
      }
      if (!mounted) return;
      setState(() {
        _url.text = config.url;
        _secret.text = config.secret ?? '';
        _sourcePath = path;
        _validationError = null;
      });
      await _testLocalDaemon(save: true);
    } catch (error) {
      if (!mounted) return;
      setState(() => _validationError = '$error');
    }
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final result = _result;
    final statusColor = result == null
        ? scheme.onSurfaceVariant
        : result.ok
        ? scheme.primary
        : scheme.error;
    final statusText = result == null
        ? null
        : result.ok
        ? (result.version == null || result.version!.isEmpty
              ? 'settingsLocalMaidCafeAgentConnected'.tr()
              : 'settingsLocalMaidCafeAgentConnectedVersion'.tr(
                  args: [result.version!],
                ))
        : (result.error ?? 'settingsLocalMaidCafeAgentFailed'.tr());
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            'settingsLocalMaidCafeAgentHint',
            style: theme.textTheme.bodyMedium,
          ).tr(),
          const SizedBox(height: 12),
          TextField(
            controller: _url,
            enabled: _loaded && !_testing,
            keyboardType: TextInputType.url,
            autocorrect: false,
            decoration: InputDecoration(
              labelText: 'settingsLocalMaidCafeAgentUrl'.tr(),
              hintText: maidAgentDefaultLocalDaemonUrl,
              isDense: true,
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _secret,
            enabled: _loaded && !_testing,
            obscureText: _obscure,
            autocorrect: false,
            enableSuggestions: false,
            decoration: InputDecoration(
              labelText: 'settingsLocalMaidCafeAgentSecret'.tr(),
              helperText: 'settingsLocalMaidCafeAgentSecretHint'.tr(),
              helperMaxLines: 3,
              isDense: true,
              suffixIcon: IconButton(
                tooltip: _obscure
                    ? 'settingsLocalMaidCafeAgentShowSecret'.tr()
                    : 'settingsLocalMaidCafeAgentHideSecret'.tr(),
                icon: Icon(
                  _obscure ? Symbols.visibility : Symbols.visibility_off,
                  size: 18,
                ),
                onPressed: () => setState(() => _obscure = !_obscure),
              ),
            ),
          ),
          if (_sourcePath != null) ...[
            const SizedBox(height: 8),
            Text(
              'settingsLocalMaidCafeAgentAutoDetected'.tr(args: [_sourcePath!]),
              style: theme.textTheme.bodySmall?.copyWith(
                color: scheme.onSurfaceVariant,
              ),
            ),
          ],
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: scheme.surfaceContainerHighest,
              borderRadius: BorderRadius.circular(MaidKitRadius.sm),
            ),
            child: SelectableText(
              'go run ./cmd/daemon --config config.local.toml\n'
              'awk -F\'"\' \'/^metricsSecret/{print \$2}\' config.local.toml',
              style: theme.textTheme.bodySmall?.copyWith(
                fontFamily: MaidKitFonts.mono,
              ),
            ),
          ),
          if (statusText != null) ...[
            const SizedBox(height: 12),
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Padding(
                  padding: const EdgeInsets.only(top: 3),
                  child: Icon(Symbols.circle, size: 10, color: statusColor),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: SelectableText(
                    statusText,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: statusColor,
                    ),
                  ),
                ),
              ],
            ),
          ],
          if (_validationError != null) ...[
            const SizedBox(height: 8),
            Text(
              _validationError!,
              style: theme.textTheme.bodySmall?.copyWith(color: scheme.error),
            ),
          ],
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              FilledButton.icon(
                onPressed: _testing || !_loaded
                    ? null
                    : () => unawaited(_testLocalDaemon(save: true)),
                icon: _testing
                    ? const SizedBox(
                        width: 14,
                        height: 14,
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : const Icon(Symbols.save, size: 18),
                label: Text('settingsLocalMaidCafeAgentSaveTest'.tr()),
              ),
              OutlinedButton.icon(
                onPressed: _testing || !_loaded
                    ? null
                    : () => unawaited(_testLocalDaemon(save: false)),
                icon: const Icon(Symbols.network_check, size: 18),
                label: Text('settingsLocalMaidCafeAgentTest'.tr()),
              ),
              TextButton.icon(
                onPressed: _testing || !_loaded
                    ? null
                    : () => unawaited(_importConfig()),
                icon: const Icon(Symbols.file_open, size: 18),
                label: Text('settingsLocalMaidCafeAgentImportConfig'.tr()),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
