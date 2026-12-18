import 'dart:async';
import 'dart:io';

import 'package:easy_localization/easy_localization.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/servers/remote_file_client_resolver.dart';
import 'package:maid_kit/servers/remote_file_system.dart';
import 'package:maid_kit/servers/server_providers.dart';
import 'package:maid_kit/shared/presentation/empty_state.dart';
import 'package:maid_kit/theme.dart';

/// Opens a folder picker dialog for [server] (or this local device when
/// [server] is null) with live path autocomplete and interactive directory
/// browsing powered by MaidKit's [RemoteFileClient] (SFTP / MaidCafe daemon).
///
/// Returns the selected absolute folder path, or null if cancelled.
Future<String?> showMaidAgentFolderPickerDialog(
  BuildContext context, {
  Server? server,
}) {
  return showDialog<String>(
    context: context,
    builder: (_) => _MaidAgentFolderPickerDialog(server: server),
  );
}

class _MaidAgentFolderPickerDialog extends ConsumerStatefulWidget {
  const _MaidAgentFolderPickerDialog({this.server});

  final Server? server;

  @override
  ConsumerState<_MaidAgentFolderPickerDialog> createState() =>
      _MaidAgentFolderPickerDialogState();
}

class _MaidAgentFolderPickerDialogState
    extends ConsumerState<_MaidAgentFolderPickerDialog> {
  final _pathController = TextEditingController();
  final _pathFocus = FocusNode(debugLabel: 'MaidAgent folder path');

  RemoteFileClient? _remoteClient;
  String _currentDir = '/';
  String _filterPrefix = '';
  List<String> _subdirs = const [];
  bool _loading = true;
  String? _error;
  Timer? _debounce;
  int _loadGen = 0;

  bool get _isLocal => widget.server == null;

  @override
  void initState() {
    super.initState();
    unawaited(_init());
  }

  @override
  void dispose() {
    _debounce?.cancel();
    _pathController.dispose();
    _pathFocus.dispose();
    final client = _remoteClient;
    _remoteClient = null;
    if (client != null) {
      unawaited(client.close());
    }
    super.dispose();
  }

  Future<void> _init() async {
    if (_isLocal) {
      if (kIsWeb) {
        if (!mounted) return;
        setState(() {
          _loading = false;
          _error = 'Local browsing is unavailable on web.';
        });
        return;
      }
      final home =
          Platform.environment['HOME'] ??
          Platform.environment['USERPROFILE'] ??
          '/';
      _setPathText(home);
      await _listDirectory(home);
      return;
    }

    try {
      final client = await resolveRemoteFileClient(
        manager: ref.read(connectionManagerProvider),
        registry: ref.read(maidCafeSessionRegistryProvider),
        server: widget.server!,
        daemonAllowed: true,
      );
      if (!mounted) {
        unawaited(client.close());
        return;
      }
      _remoteClient = client;
      String startDir = '/';
      try {
        startDir = await client.absolute('.');
      } catch (_) {
        startDir = '/';
      }
      if (!mounted) return;
      _setPathText(startDir);
      await _listDirectory(startDir);
    } catch (error) {
      if (!mounted) return;
      _setPathText('/');
      setState(() {
        _loading = false;
        _error = '$error';
      });
    }
  }

  void _setPathText(String path) {
    _pathController.value = TextEditingValue(
      text: path,
      selection: TextSelection.collapsed(offset: path.length),
    );
  }

  Future<void> _listDirectory(String dir, {String filterPrefix = ''}) async {
    final normalized = _normalizePath(dir);
    final gen = ++_loadGen;
    setState(() {
      _loading = true;
      _error = null;
      _currentDir = normalized;
      _filterPrefix = filterPrefix;
    });

    try {
      final names = <String>[];
      if (_isLocal) {
        final d = Directory(normalized);
        if (await d.exists()) {
          await for (final entity in d.list(followLinks: false)) {
            if (entity is Directory) {
              final name = _basename(entity.path);
              if (name.isNotEmpty) names.add(name);
            }
          }
        } else {
          throw StateError('Directory "$normalized" does not exist.');
        }
      } else {
        final client = _remoteClient;
        if (client == null) {
          throw StateError('Not connected to host.');
        }
        final entries = await client.listdir(normalized);
        for (final entry in entries) {
          final name = entry.filename;
          if (name == '.' || name == '..') continue;
          if (entry.attr.isDirectory) {
            names.add(name);
          }
        }
      }

      names.sort((a, b) {
        final aHidden = a.startsWith('.');
        final bHidden = b.startsWith('.');
        if (aHidden != bHidden) return aHidden ? 1 : -1;
        return a.toLowerCase().compareTo(b.toLowerCase());
      });

      if (!mounted || gen != _loadGen) return;
      setState(() {
        _subdirs = names;
        _loading = false;
      });
    } catch (error) {
      if (!mounted || gen != _loadGen) return;
      setState(() {
        _subdirs = const [];
        _loading = false;
        _error = '$error';
      });
    }
  }

  void _onPathChanged(String raw) {
    _debounce?.cancel();
    final trimmed = raw.trim();
    setState(() {});
    if (!trimmed.startsWith('/')) return;

    _debounce = Timer(const Duration(milliseconds: 180), () {
      if (!mounted) return;
      if (trimmed.endsWith('/')) {
        unawaited(_listDirectory(trimmed, filterPrefix: ''));
      } else {
        final parent = _parentDir(trimmed);
        final prefix = _basename(trimmed);
        if (parent == _currentDir && _error == null) {
          setState(() => _filterPrefix = prefix);
        } else {
          unawaited(_listDirectory(parent, filterPrefix: prefix));
        }
      }
    });
  }

  void _enterFolder(String name) {
    final next = _currentDir == '/' ? '/$name' : '$_currentDir/$name';
    _setPathText(next);
    unawaited(_listDirectory(next));
    _pathFocus.requestFocus();
  }

  void _goUp() {
    if (_currentDir == '/') return;
    final parent = _parentDir(_currentDir);
    _setPathText(parent);
    unawaited(_listDirectory(parent));
  }

  List<String> get _visibleSubdirs {
    final q = _filterPrefix.trim().toLowerCase();
    if (q.isEmpty) return _subdirs;
    return [
      for (final name in _subdirs)
        if (name.toLowerCase().startsWith(q)) name,
      for (final name in _subdirs)
        if (!name.toLowerCase().startsWith(q) && name.toLowerCase().contains(q))
          name,
    ];
  }

  KeyEventResult _handleKey(FocusNode node, KeyEvent event) {
    if (event is! KeyDownEvent) return KeyEventResult.ignored;
    if (event.logicalKey == LogicalKeyboardKey.tab) {
      final matches = _visibleSubdirs;
      if (matches.isNotEmpty) {
        _enterFolder(matches.first);
        return KeyEventResult.handled;
      }
    }
    if (event.logicalKey == LogicalKeyboardKey.enter) {
      final path = _normalizePath(_pathController.text.trim());
      if (path.startsWith('/')) {
        if (path != _currentDir) {
          unawaited(_listDirectory(path));
        } else {
          Navigator.of(context).pop(path);
        }
        return KeyEventResult.handled;
      }
    }
    return KeyEventResult.ignored;
  }

  Future<void> _pickNativeFolder() async {
    final uri = await FilePicker.pickDirectory();
    if (uri == null || !mounted) return;
    final picked = uri.scheme == 'file' ? uri.toFilePath() : uri.path;
    if (picked.isEmpty) return;
    _setPathText(picked);
    await _listDirectory(picked);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final rawPath = _pathController.text.trim();
    final validPath = rawPath.startsWith('/');
    final normalizedPath = validPath ? _normalizePath(rawPath) : '';
    final folderLabel = validPath ? _basename(normalizedPath) : '';
    final visible = _visibleSubdirs;

    return AlertDialog(
      title: Row(
        children: [
          Icon(Symbols.create_new_folder, size: 20, color: scheme.primary),
          const SizedBox(width: MaidKitSpace.xs),
          Expanded(child: Text('agentHostAddFolder'.tr())),
        ],
      ),
      content: SizedBox(
        width: 480,
        height: 360,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Focus(
                    onKeyEvent: _handleKey,
                    child: TextField(
                      controller: _pathController,
                      focusNode: _pathFocus,
                      autofocus: true,
                      style: theme.textTheme.bodyMedium?.copyWith(
                        fontFamily: MaidKitFonts.mono,
                      ),
                      decoration: InputDecoration(
                        isDense: true,
                        labelText: 'agentHostCwd'.tr(),
                        hintText: '/home/user/project',
                        prefixIcon: const Icon(Symbols.folder, size: 18),
                      ),
                      onChanged: _onPathChanged,
                    ),
                  ),
                ),
                if (_isLocal && !kIsWeb) ...[
                  const SizedBox(width: MaidKitSpace.xs),
                  IconButton.filledTonal(
                    tooltip: 'agentHostBrowseFolder'.tr(),
                    onPressed: () => unawaited(_pickNativeFolder()),
                    icon: const Icon(Symbols.folder_open, size: 18),
                  ),
                ],
              ],
            ),
            const SizedBox(height: MaidKitSpace.sm),
            Expanded(
              child: Container(
                decoration: BoxDecoration(
                  color: scheme.surfaceContainer,
                  borderRadius: BorderRadius.circular(MaidKitRadius.sm),
                ),
                child: _loading
                    ? const Center(
                        child: CircularProgressIndicator(strokeWidth: 2),
                      )
                    : _error != null
                    ? MaidKitEmptyState(
                        compact: true,
                        icon: Symbols.folder_off,
                        title: 'agentHostBrowseUnavailable'.tr(),
                        description: _error,
                      )
                    : ListView.builder(
                        padding: const EdgeInsets.symmetric(
                          vertical: MaidKitSpace.xs,
                        ),
                        itemCount:
                            visible.length + (_currentDir != '/' ? 1 : 0),
                        itemBuilder: (context, index) {
                          if (_currentDir != '/' && index == 0) {
                            return ListTile(
                              dense: true,
                              visualDensity: VisualDensity.compact,
                              leading: Icon(
                                Symbols.drive_folder_upload,
                                size: 18,
                                color: scheme.onSurfaceVariant,
                              ),
                              title: Text(
                                '..',
                                style: theme.textTheme.bodySmall?.copyWith(
                                  fontFamily: MaidKitFonts.mono,
                                ),
                              ),
                              onTap: _goUp,
                            );
                          }
                          final name =
                              visible[index - (_currentDir != '/' ? 1 : 0)];
                          return ListTile(
                            dense: true,
                            visualDensity: VisualDensity.compact,
                            leading: Icon(
                              Symbols.folder,
                              size: 18,
                              color: scheme.primary,
                            ),
                            title: Text(
                              name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: theme.textTheme.bodySmall?.copyWith(
                                fontFamily: MaidKitFonts.mono,
                              ),
                            ),
                            trailing: Icon(
                              Symbols.chevron_right,
                              size: 16,
                              color: scheme.onSurfaceVariant,
                            ),
                            onTap: () => _enterFolder(name),
                          );
                        },
                      ),
              ),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(),
          child: Text('agentHostCancel'.tr()),
        ),
        FilledButton(
          onPressed: validPath
              ? () => Navigator.of(context).pop(normalizedPath)
              : null,
          child: Text(
            folderLabel.isNotEmpty
                ? '${'agentHostAddFolderConfirm'.tr()} "$folderLabel"'
                : 'agentHostAddFolderConfirm'.tr(),
          ),
        ),
      ],
    );
  }
}

String _normalizePath(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return '/';
  if (trimmed.length > 1 && trimmed.endsWith('/')) {
    return trimmed.substring(0, trimmed.length - 1);
  }
  return trimmed;
}

String _parentDir(String path) {
  final normalized = _normalizePath(path);
  if (normalized == '/') return '/';
  final slash = normalized.lastIndexOf('/');
  return slash <= 0 ? '/' : normalized.substring(0, slash);
}

String _basename(String path) {
  final normalized = _normalizePath(path);
  if (normalized == '/') return '/';
  final slash = normalized.lastIndexOf('/');
  return slash >= 0 ? normalized.substring(slash + 1) : normalized;
}
