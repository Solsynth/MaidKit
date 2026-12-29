import 'dart:async';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:material_ui/material_ui.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';

import 'package:maid_kit/platform/platform_support.dart';
import 'package:maid_kit/shared/presentation/maidkit_alert.dart';
import 'package:maid_kit/shared/services/package_info_provider.dart';
import 'package:maid_kit/theme.dart';

import 'server_providers.dart';
import 'cloud_sync_service.dart';
import 'database_backup_service.dart';
import 'vault_create_page.dart';
import 'vault_file_storage.dart';
import 'vault_service.dart';

/// Whether the vault is unlocked, and therefore whether the workspace — which
/// merges its pane tab strip into the window title bar — is on screen.
final vaultUnlockedProvider = NotifierProvider<VaultUnlocked, bool>(
  VaultUnlocked.new,
);

class VaultUnlocked extends Notifier<bool> {
  @override
  bool build() => false;

  void set(bool value) {
    if (state != value) state = value;
  }
}

class VaultGate extends ConsumerStatefulWidget {
  const VaultGate({super.key, required this.child});
  final Widget child;

  @override
  ConsumerState<VaultGate> createState() => _VaultGateState();
}

class _VaultGateState extends ConsumerState<VaultGate>
    with WidgetsBindingObserver {
  final _password = TextEditingController();
  final _passwordFocusNode = FocusNode();
  bool _unlocked = false;

  void _setUnlocked(bool value) {
    setState(() => _unlocked = value);
    ref.read(vaultUnlockedProvider.notifier).set(value);
  }

  bool _busy = false;
  bool _blankPasswordAttempted = false;
  bool _biometricAutoPrompted = false;
  int _vaultGeneration = 0;
  Timer? _autoSyncTimer;
  bool _autoSyncing = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _autoSyncTimer = Timer.periodic(
      const Duration(minutes: 5),
      (_) => _autoSync(),
    );
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _autoSyncTimer?.cancel();
    _password.dispose();
    _passwordFocusNode.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _autoSync();
  }

  Future<void> _autoSync() async {
    if (!_unlocked || _autoSyncing || !mounted) return;
    _autoSyncing = true;
    try {
      final vault = ref.read(vaultServiceProvider);
      final password = await vault.syncPassphrase();
      if (password == null || !mounted) return;
      final sync = ref.read(cloudSyncServiceProvider);
      if (await sync.configuration() == null || !mounted) return;
      final backup = DatabaseBackupService(ref.read(databaseProvider), vault);
      await sync.sync(
        archive: await backup.exportArchive(password),
        applyArchive: (archive) => backup.importArchive(archive, password),
        compareAndMergeArchive:
            ({required localArchive, required remoteArchive}) =>
                backup.compareAndMergeArchives(
                  localArchive: localArchive,
                  remoteArchive: remoteArchive,
                  password: password,
                ),
        contentFingerprint: backup.contentFingerprint,
      );
      if (mounted) ref.invalidate(cloudSyncConfigurationProvider);
    } catch (_) {
      // Auto-sync is best effort. Manual sync remains available for errors.
    } finally {
      _autoSyncing = false;
    }
  }

  String _friendlyError(Object error) => error is VaultAlreadyExistsException
      ? 'vaultBrowserSingleVault'.tr()
      : error.toString().replaceFirst(
          RegExp(r'^(Bad state|ArgumentError): '),
          '',
        );
  void _retryVaultOpen() {
    ref.invalidate(vaultExistsProvider);
  }

  /// Puts the caret back in the password field after a failed attempt.
  ///
  /// `autofocus` only fires when the field is first inserted, but a busy
  /// attempt disables it (`enabled: !_busy`), which drops that focus. Startup
  /// hits this with the automatic blank-password probe, and a failed submit or
  /// biometric scan does the same, so re-arm it once the gate is interactive.
  void _focusPasswordField() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _unlocked || _busy) return;
      final node = _passwordFocusNode;
      if (!node.hasFocus) node.requestFocus();
    });
  }

  /// Shows the biometric prompt at startup on mobile, where reaching the
  /// password field means defeating the on-screen keyboard first.
  ///
  /// Prompts once per locked view: a cancelled scan leaves the password field
  /// (autofocused and already selected) as the manual path, and the small
  /// fingerprint button in that field re-arms the prompt. Only the startup
  /// view schedules this, because a mobile app that was merely backgrounded
  /// should not demand a scan on every resume.
  void _maybeAutoPromptBiometrics() {
    if (!isMobilePlatform || _biometricAutoPrompted || _unlocked || _busy) {
      return;
    }
    _biometricAutoPrompted = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || _unlocked || _busy) return;
      unawaited(_unlockWithBiometrics(silent: true));
    });
  }

  void _scheduleBlankPasswordUnlock({
    required bool hasVault,
    required String? activeFile,
    required List<String> vaultFiles,
  }) {
    final onlyVaultIsActive = activeFile == null
        ? vaultFiles.isEmpty
        : vaultFiles.length == 1 && vaultFiles.single == activeFile;
    if (!hasVault ||
        !onlyVaultIsActive ||
        _blankPasswordAttempted ||
        _unlocked ||
        _busy) {
      return;
    }
    _blankPasswordAttempted = true;
    final generation = _vaultGeneration;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted ||
          generation != _vaultGeneration ||
          activeFile != ref.read(activeVaultFileProvider) ||
          _unlocked ||
          _busy) {
        return;
      }
      unawaited(_unlockWithBlankPassword(generation, activeFile));
    });
  }

  Future<void> _unlockWithBlankPassword(
    int generation,
    String? activeFile,
  ) async {
    final vault = ref.read(vaultServiceProvider);
    try {
      final emptyPassword = await vault.hasEmptyPassword();
      if (!mounted ||
          generation != _vaultGeneration ||
          activeFile != ref.read(activeVaultFileProvider) ||
          _unlocked ||
          _busy) {
        return;
      }
      if (emptyPassword == false) return;
    } catch (_) {
      return;
    }
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      final unlocked = await vault.unlockWithPassword('');
      if (!mounted ||
          generation != _vaultGeneration ||
          activeFile != ref.read(activeVaultFileProvider)) {
        return;
      }
      if (unlocked) {
        _setUnlocked(true);
        unawaited(_autoSync());
      }
    } catch (_) {
      // A failed automatic attempt should leave the normal password prompt
      // available without displaying an invalid-password error.
    } finally {
      if (mounted &&
          generation == _vaultGeneration &&
          activeFile == ref.read(activeVaultFileProvider) &&
          !_unlocked) {
        setState(() => _busy = false);
        _focusPasswordField();
      }
    }
  }

  /// Pressing Enter (or the main button) with an empty password cannot unlock
  /// a vault, so when biometric unlock is armed it wakes the biometric prompt
  /// instead of submitting a doomed attempt. Typing a password submits as
  /// before.
  void _primarySubmit(bool hasVault) {
    if (_busy) return;
    if (_password.text.isEmpty) {
      final enabled =
          ref.read(biometricUnlockEnabledProvider).asData?.value ?? false;
      if (enabled && !kIsWeb) {
        unawaited(_unlockWithBiometrics());
        return;
      }
    }
    unawaited(_submit(hasVault));
  }

  Future<void> _submit(bool exists) async {
    if (_busy) return;
    setState(() {
      _error = null;
      _busy = true;
    });
    final vault = ref.read(vaultServiceProvider);
    try {
      var downloadedCloudVault = false;
      if (exists) {
        final ok = await vault.unlockWithPassword(_password.text);
        if (!ok) {
          throw StateError('vaultInvalidPassword'.tr());
        }
      } else {
        final sync = ref.read(cloudSyncServiceProvider);
        final configuration = await sync.configuration();
        final isCloudDownload = configuration?.pendingDownload == true;
        await vault.create(_password.text);
        if (isCloudDownload) {
          final backup = DatabaseBackupService(
            ref.read(databaseProvider),
            vault,
          );
          try {
            await sync.sync(
              archive: await backup.exportArchive(_password.text),
              applyArchive: (archive) =>
                  backup.importArchive(archive, _password.text),
              conflictResolution: CloudSyncConflictResolution.downloadRemote,
              contentFingerprint: backup.contentFingerprint,
            );
            await sync.completePendingDownload();
            ref.invalidate(cloudSyncConfigurationProvider);
            downloadedCloudVault = true;
          } on CloudSyncException {
            await vault.discardNewVault();
            rethrow;
          } catch (_) {
            await vault.discardNewVault();
            throw StateError('vaultDownloadedPasswordInvalid'.tr());
          }
        }
      }
      if (mounted) {
        _setUnlocked(true);
        if (!downloadedCloudVault) unawaited(_autoSync());
      }
    } catch (error) {
      if (mounted) setState(() => _error = _friendlyError(error));
    } finally {
      if (mounted && !_unlocked) {
        setState(() => _busy = false);
        _focusPasswordField();
      }
    }
  }

  Future<void> _unlockWithBiometrics({bool silent = false}) async {
    if (_busy) return;
    setState(() {
      _error = null;
      _busy = true;
    });
    try {
      final unlocked = await ref
          .read(vaultServiceProvider)
          .unlockWithBiometrics();
      if (unlocked && mounted) {
        _setUnlocked(true);
        unawaited(_autoSync());
      }
    } catch (error) {
      // A cancelled or failed automatic scan is not an error worth showing
      // on mobile: the password field is already focused as the manual path,
      // and re-prompting right away would just re-show the same dialog.
      if (mounted && !(silent && isMobilePlatform)) {
        setState(() => _error = _friendlyError(error));
      }
    } finally {
      if (mounted && !_unlocked) {
        setState(() => _busy = false);
        _focusPasswordField();
      }
    }
  }

  Future<void> _openVaultFile() async {
    if (_busy || !vaultFileImportSupported) return;
    final file = await FilePicker.pickFile(
      type: FileType.custom,
      allowedExtensions: const ['sqlite', 'db', 'maidkit'],
    );
    final path = file?.path;
    if (path == null) return;
    try {
      final storage = ref.read(vaultFileStorageProvider);
      final managedPath = await storage.importVault(path);
      await ref
          .read(vaultLabelsProvider.notifier)
          .rename(managedPath, storage.fileName(path));
      await ref.read(activeVaultFileProvider.notifier).select(managedPath);
    } on FileSystemException catch (error) {
      if (mounted) setState(() => _error = _friendlyError(error));
      return;
    }
    if (mounted) {
      setState(() {
        _error = null;
        _password.clear();
      });
    }
  }

  Future<void> _openCreatePage() async {
    if (_busy) return;
    final created = await Navigator.of(context)
        .push<bool>(MaterialPageRoute(builder: (_) => const VaultCreatePage()));
    if (created == true && mounted) {
      _setUnlocked(true);
      unawaited(_autoSync());
    }
  }

  Future<void> _selectVault(String path) async {
    if (_busy) return;
    await ref.read(activeVaultFileProvider.notifier).select(path);
    if (!mounted) return;
    setState(() {
      _error = null;
      _password.clear();
    });
  }

  /// Erases the browser's vault after a confirmation.
  ///
  /// There is no vault file to delete in a browser and no way back into one
  /// whose password is gone, so this is the only exit from the locked screen.
  /// A linked cloud copy survives, and the gate returns to its create view,
  /// where the cloud copy can be downloaded again.
  Future<void> _resetBrowserVault() async {
    if (_busy) return;
    final confirmed = await showMaidKitConfirmAlert(
      'vaultResetBrowserMessage'.tr(),
      'vaultResetBrowserTitle'.tr(),
      icon: Symbols.delete_forever_rounded,
      isDanger: true,
    );
    if (!confirmed || !mounted) return;
    setState(() => _busy = true);
    try {
      await ref.read(vaultServiceProvider).erase();
    } catch (error) {
      if (mounted) {
        setState(() {
          _error = _friendlyError(error);
          _busy = false;
        });
      }
      return;
    }
    if (!mounted) return;
    setState(() {
      _busy = false;
      _error = null;
      _password.clear();
      _blankPasswordAttempted = false;
      _vaultGeneration++;
    });
    ref.invalidate(vaultExistsProvider);
  }

  @override
  Widget build(BuildContext context) {
    ref.listen<String?>(activeVaultFileProvider, (previous, next) {
      if (previous != next && mounted) {
        _vaultGeneration++;
        _setUnlocked(false);
        setState(() {
          _busy = false;
          _blankPasswordAttempted = false;
          _error = null;
          _password.clear();
        });
      }
    });
    ref.listen<AsyncValue<bool>>(vaultExistsProvider, (_, next) {
      if (next.asData?.value == true) {
        _scheduleBlankPasswordUnlock(
          hasVault: true,
          activeFile: ref.read(activeVaultFileProvider),
          vaultFiles: ref.read(vaultFilesProvider),
        );
      }
    });
    final exists = ref.watch(vaultExistsProvider);
    final browserVault = ref.watch(browserVaultProvider);
    final biometricEnabled = ref.watch(biometricUnlockEnabledProvider);
    final cloudConfiguration = ref.watch(cloudSyncConfigurationProvider);
    final activeFile = ref.watch(activeVaultFileProvider);
    final vaultFiles = ref.watch(vaultFilesProvider);
    final vaultLabels = ref.watch(vaultLabelsProvider);
    final activeVaultLabel = activeFile == null
        ? ''
        : vaultLabels[activeFile] ??
              ref.read(vaultFileStorageProvider).fileName(activeFile);
    final theme = Theme.of(context);
    final packageInfo = ref.watch(packageInfoProvider);
    final showBiometricUnlock = biometricEnabled.asData?.value ?? false;
    final showBiometricUnlockFailed = !biometricEnabled.hasValue;
    final isCloudDownload =
        cloudConfiguration.asData?.value?.pendingDownload == true;

    return AnimatedSwitcher(
      duration: const Duration(milliseconds: 300),
      switchInCurve: Curves.easeOut,
      switchOutCurve: Curves.easeOut,
      transitionBuilder: (child, animation) =>
          FadeTransition(opacity: animation, child: child),
      child: _unlocked
          ? KeyedSubtree(
              key: const ValueKey('vault_gate_unlocked'),
              child: widget.child,
            )
          : KeyedSubtree(
              key: const ValueKey('vault_gate_locked'),
              child: exists.when(
                loading: () => const Scaffold(
                  body: Center(child: CircularProgressIndicator()),
                ),
                error: (error, stack) => Scaffold(
                  body: Center(
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Text('vaultOpenError'.tr(args: [error.toString()])),
                        const SizedBox(height: 12),
                        Text(
                          stack.toString().split('\n').take(8).join('\n'),
                          style: const TextStyle(fontSize: 10),
                        ),
                        const SizedBox(height: 12),
                        OutlinedButton(
                          onPressed: _retryVaultOpen,
                          child: Text('commonRetry'.tr()),
                        ),
                      ],
                    ),
                  ),
                ),
                data: (hasVault) {
                  if (hasVault &&
                      (biometricEnabled.asData?.value ?? false) &&
                      !showBiometricUnlockFailed) {
                    _maybeAutoPromptBiometrics();
                  }
                  return Scaffold(
                    body: SafeArea(
                      child: Stack(
                        fit: StackFit.expand,
                        children: [
                          LayoutBuilder(
                            builder: (context, constraints) => SingleChildScrollView(
                              child: ConstrainedBox(
                                constraints: BoxConstraints(
                                  minHeight: constraints.maxHeight,
                                ),
                                child: Center(
                                  child: ConstrainedBox(
                                    constraints: const BoxConstraints(
                                      maxWidth: 420,
                                    ),
                                    child: Padding(
                                      padding: const EdgeInsets.all(24),
                                      child: Column(
                                        mainAxisSize: MainAxisSize.min,
                                        crossAxisAlignment:
                                            CrossAxisAlignment.stretch,
                                        children: [
                                          Center(
                                            child: ClipRRect(
                                              borderRadius:
                                                  BorderRadius.circular(
                                                    MaidKitRadius.lg,
                                                  ),
                                              child: Image.asset(
                                                'assets/icons/icon.png',
                                                width: 72,
                                                height: 72,
                                                errorBuilder: (_, _, _) =>
                                                    Container(
                                                      width: 72,
                                                      height: 72,
                                                      alignment:
                                                          Alignment.center,
                                                      color: theme
                                                          .colorScheme
                                                          .surfaceContainerHighest,
                                                      child: Icon(
                                                        Symbols.lock,
                                                        size: 36,
                                                        color: theme
                                                            .colorScheme
                                                            .primary,
                                                      ),
                                                    ),
                                              ),
                                            ),
                                          ),
                                          const SizedBox(height: 20),
                                          Text(
                                            hasVault
                                                ? 'vaultUnlockTitle'.tr()
                                                : isCloudDownload
                                                ? 'vaultDownloadedTitle'.tr()
                                                : 'vaultCreateTitle'.tr(),
                                            style: theme.textTheme.headlineSmall
                                                ?.copyWith(
                                                  fontWeight: FontWeight.w600,
                                                ),
                                            textAlign: TextAlign.center,
                                          ),
                                          const SizedBox(height: 8),
                                          Text(
                                            hasVault
                                                ? 'vaultUnlockSubtitle'.tr()
                                                : isCloudDownload
                                                ? 'vaultDownloadedSubtitle'.tr()
                                                : 'vaultCreateSubtitle'.tr(),
                                            style: theme.textTheme.bodyMedium
                                                ?.copyWith(
                                                  color: theme
                                                      .colorScheme
                                                      .onSurfaceVariant,
                                                ),
                                            textAlign: TextAlign.center,
                                          ),
                                          const SizedBox(height: 24),
                                          if (browserVault)
                                            // A browser has exactly one vault
                                            // and cannot switch files, so there
                                            // is nothing to pick: show it as a
                                            // static label.
                                            Row(
                                              children: [
                                                Icon(
                                                  Symbols.lock,
                                                  size: 18,
                                                  color: theme
                                                      .colorScheme
                                                      .onSurfaceVariant,
                                                ),
                                                const SizedBox(width: 8),
                                                Expanded(
                                                  child: Text(
                                                    activeVaultLabel,
                                                    overflow:
                                                        TextOverflow.ellipsis,
                                                  ),
                                                ),
                                              ],
                                            )
                                          else if (vaultFiles.isNotEmpty) ...[
                                            DropdownButtonFormField<String>(
                                              key: ValueKey(activeFile),
                                              initialValue: activeFile,
                                              isExpanded: true,
                                              decoration: InputDecoration(
                                                labelText: 'vaultSelectLabel'
                                                    .tr(),
                                              ),
                                              onChanged: _busy
                                                  ? null
                                                  : (value) {
                                                      if (value != null) {
                                                        _selectVault(value);
                                                      }
                                                    },
                                              items: [
                                                for (final path in vaultFiles)
                                                  DropdownMenuItem(
                                                    value: path,
                                                    child: Text(
                                                      vaultLabels[path] ??
                                                          ref
                                                              .read(
                                                                vaultFileStorageProvider,
                                                              )
                                                              .fileName(path),
                                                      overflow:
                                                          TextOverflow.ellipsis,
                                                    ),
                                                  ),
                                              ],
                                            ),
                                          ],
                                          if (hasVault || isCloudDownload) ...[
                                            const SizedBox(height: 12),
                                            TextField(
                                              controller: _password,
                                              focusNode: _passwordFocusNode,
                                              obscureText: true,
                                              autofocus: true,
                                              enabled: !_busy,
                                              onSubmitted: (_) =>
                                                  _primarySubmit(hasVault),
                                              decoration: InputDecoration(
                                                labelText: 'vaultPasswordLabel'
                                                    .tr(),
                                                suffix: showBiometricUnlock
                                                    ? SizedBox(
                                                        height: 26,
                                                        width: 26,
                                                        child: Center(
                                                          child: IconButton(
                                                            icon: const Icon(
                                                              Symbols
                                                                  .fingerprint,
                                                            ),
                                                            onPressed: _busy
                                                                ? null
                                                                : _unlockWithBiometrics,
                                                            tooltip: 'vaultBiometricAction'
                                                                .tr(),
                                                            constraints:
                                                                const BoxConstraints(),
                                                            padding: .zero,
                                                            iconSize: 20,
                                                          ),
                                                        ),
                                                      )
                                                    : null,
                                              ),
                                            ),
                                          ],
                                          if (_error != null)
                                            Padding(
                                              padding: const EdgeInsets.only(
                                                top: 12,
                                              ),
                                              child: Text(
                                                _error!,
                                                style: TextStyle(
                                                  color:
                                                      theme.colorScheme.error,
                                                ),
                                              ),
                                            ),
                                          const SizedBox(height: 16),
                                          FilledButton(
                                            onPressed: _busy
                                                ? null
                                                : hasVault
                                                ? () => _primarySubmit(true)
                                                : isCloudDownload
                                                ? () => _submit(false)
                                                : _openCreatePage,
                                            child: _busy
                                                ? const SizedBox(
                                                    height: 18,
                                                    width: 18,
                                                    child:
                                                        CircularProgressIndicator(
                                                          strokeWidth: 2,
                                                        ),
                                                  )
                                                : Text(
                                                    hasVault
                                                        ? 'vaultUnlockAction'
                                                              .tr()
                                                        : isCloudDownload
                                                        ? 'vaultDownloadedAction'
                                                              .tr()
                                                        : 'vaultAddAction'.tr(),
                                                  ),
                                          ),
                                          const SizedBox(height: 8),
                                          if (vaultFileImportSupported)
                                            OutlinedButton.icon(
                                              onPressed: _busy
                                                  ? null
                                                  : _openVaultFile,
                                              icon: const Icon(
                                                Symbols.folder_open,
                                              ),
                                              label: Text(
                                                'vaultOpenFileAction'.tr(),
                                              ),
                                            ),
                                          if (hasVault && browserVault) ...[
                                            const SizedBox(height: 4),
                                            TextButton.icon(
                                              onPressed: _busy
                                                  ? null
                                                  : _resetBrowserVault,
                                              icon: const Icon(
                                                Symbols.delete_forever_rounded,
                                              ),
                                              label: Text(
                                                'vaultResetBrowserAction'.tr(),
                                              ),
                                            ),
                                          ],
                                        ],
                                      ),
                                    ),
                                  ),
                                ),
                              ),
                            ),
                          ),
                          Positioned(
                            left: 0,
                            right: 0,
                            bottom: 8,
                            child: Center(
                              child: packageInfo.maybeWhen(
                                data: (info) => Text(
                                  'Build ${info.version}+${info.buildNumber}',
                                  style: theme.textTheme.bodySmall?.copyWith(
                                    color: theme.colorScheme.onSurfaceVariant,
                                  ),
                                ),
                                orElse: () => const SizedBox.shrink(),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  );
                },
              ),
            ),
    );
  }
}
