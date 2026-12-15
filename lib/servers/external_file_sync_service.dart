import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:flutter/foundation.dart'
    show TargetPlatform, defaultTargetPlatform, kIsWeb;
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:watcher/watcher.dart';

import 'package:maid_kit/data/local/app_database.dart';
import 'package:maid_kit/platform/platform_support.dart';

import 'remote_file_client_resolver.dart';
import 'remote_file_system.dart';
import 'server_providers.dart';

const _prefExternalEditorPreset = 'fileEditor.externalEditorPreset';
const _prefExternalEditorCustomCommand =
    'fileEditor.externalEditorCustomCommand';

/// Presets for launching an external desktop editor.
enum ExternalEditorPreset {
  system,
  vscode,
  cursor,
  zed,
  sublime,
  custom;

  String get id => name;

  String? get cliCommand => switch (this) {
    ExternalEditorPreset.system => null,
    ExternalEditorPreset.vscode => 'code',
    ExternalEditorPreset.cursor => 'cursor',
    ExternalEditorPreset.zed => 'zed',
    ExternalEditorPreset.sublime => 'subl',
    ExternalEditorPreset.custom => null,
  };

  String get label => switch (this) {
    ExternalEditorPreset.system => 'System default',
    ExternalEditorPreset.vscode => 'VS Code',
    ExternalEditorPreset.cursor => 'Cursor',
    ExternalEditorPreset.zed => 'Zed',
    ExternalEditorPreset.sublime => 'Sublime Text',
    ExternalEditorPreset.custom => 'Custom command',
  };

  static ExternalEditorPreset fromId(String? raw) {
    for (final preset in values) {
      if (preset.id == raw) return preset;
    }
    return ExternalEditorPreset.system;
  }
}

/// Persisted external editor configuration.
class ExternalEditorConfig {
  const ExternalEditorConfig({
    this.preset = ExternalEditorPreset.system,
    this.customCommand = '',
  });

  final ExternalEditorPreset preset;
  final String customCommand;

  String? effectiveCommand() => switch (preset) {
    ExternalEditorPreset.system => null,
    ExternalEditorPreset.custom =>
      customCommand.trim().isEmpty ? null : customCommand.trim(),
    _ => preset.cliCommand,
  };
}

Future<ExternalEditorConfig> loadExternalEditorConfig() async {
  final prefs = await SharedPreferences.getInstance();
  final preset = ExternalEditorPreset.fromId(
    prefs.getString(_prefExternalEditorPreset),
  );
  final customCommand = prefs.getString(_prefExternalEditorCustomCommand) ?? '';
  return ExternalEditorConfig(preset: preset, customCommand: customCommand);
}

Future<void> saveExternalEditorConfig(ExternalEditorConfig config) async {
  final prefs = await SharedPreferences.getInstance();
  await prefs.setString(_prefExternalEditorPreset, config.preset.id);
  await prefs.setString(_prefExternalEditorCustomCommand, config.customCommand);
}

/// Lifecycle state of an active external-edit mirror session.
enum ExternalSyncStatus {
  downloading,
  watching,
  syncing,
  synced,
  error,
  stopped,
}

/// Immutable snapshot of one remote file being edited in an external desktop app.
class ExternalEditSession {
  const ExternalEditSession({
    required this.key,
    required this.serverId,
    required this.serverName,
    required this.remotePath,
    required this.fileName,
    required this.localPath,
    required this.mirrorDirPath,
    required this.status,
    required this.lastSyncedHash,
    this.lastSyncedAt,
    this.lastError,
    this.syncCount = 0,
  });

  final String key;
  final int serverId;
  final String serverName;
  final String remotePath;
  final String fileName;
  final String localPath;
  final String mirrorDirPath;
  final ExternalSyncStatus status;
  final String lastSyncedHash;
  final DateTime? lastSyncedAt;
  final String? lastError;
  final int syncCount;

  bool get isActive => status != ExternalSyncStatus.stopped;

  ExternalEditSession copyWith({
    ExternalSyncStatus? status,
    String? lastSyncedHash,
    DateTime? lastSyncedAt,
    String? lastError,
    bool clearError = false,
    int? syncCount,
  }) {
    return ExternalEditSession(
      key: key,
      serverId: serverId,
      serverName: serverName,
      remotePath: remotePath,
      fileName: fileName,
      localPath: localPath,
      mirrorDirPath: mirrorDirPath,
      status: status ?? this.status,
      lastSyncedHash: lastSyncedHash ?? this.lastSyncedHash,
      lastSyncedAt: lastSyncedAt ?? this.lastSyncedAt,
      lastError: clearError ? null : (lastError ?? this.lastError),
      syncCount: syncCount ?? this.syncCount,
    );
  }
}

/// Emitted whenever a local change from an external editor finishes syncing
/// to the remote server, so an open in-app editor tab can update its buffer.
class ExternalFileSyncedEvent {
  const ExternalFileSyncedEvent({
    required this.key,
    required this.serverId,
    required this.remotePath,
    required this.bytes,
    required this.syncedAt,
  });

  final String key;
  final int serverId;
  final String remotePath;
  final List<int> bytes;
  final DateTime syncedAt;
}

String externalEditSessionKey(int serverId, String remotePath) =>
    '$serverId::$remotePath';

/// Launches a local file in the system default app or a specific CLI editor.
typedef ExternalEditorLauncher = Future<void> Function(
  String localPath, {
  String? editorCommand,
});

/// Opens a [RemoteFileClient] for a given [Server].
typedef ExternalRemoteClientOpener = Future<RemoteFileClient> Function(
  Server server,
);

/// Provides the root directory where local mirror folders are stored.
typedef ExternalMirrorRootProvider = Future<Directory> Function();

/// Default desktop launcher for opening a file in an external editor.
Future<void> launchLocalFileInExternalEditor(
  String localPath, {
  String? editorCommand,
}) async {
  if (!isDesktopPlatform) {
    throw UnsupportedError('External editors are only supported on desktop.');
  }

  final command = editorCommand?.trim();
  if (command != null && command.isNotEmpty) {
    final parts = _splitCommandLine(command);
    if (parts.isEmpty) {
      throw ArgumentError('External editor command is empty.');
    }
    final executable = parts.first;
    final args = [...parts.skip(1), localPath];
    final result = await Process.run(
      executable,
      args,
      runInShell: defaultTargetPlatform == TargetPlatform.windows,
    );
    if (result.exitCode != 0) {
      final stderrText = '${result.stderr}'.trim();
      throw ProcessException(
        executable,
        args,
        stderrText.isEmpty ? 'Exited with code ${result.exitCode}' : stderrText,
        result.exitCode,
      );
    }
    return;
  }

  if (defaultTargetPlatform == TargetPlatform.macOS) {
    final result = await Process.run('open', [localPath]);
    if (result.exitCode != 0) {
      throw ProcessException(
        'open',
        [localPath],
        '${result.stderr}'.trim(),
        result.exitCode,
      );
    }
    return;
  }

  if (defaultTargetPlatform == TargetPlatform.windows) {
    final result = await Process.run('cmd', [
      '/c',
      'start',
      '',
      localPath,
    ], runInShell: false);
    if (result.exitCode != 0) {
      throw ProcessException(
        'cmd',
        ['/c', 'start', '', localPath],
        '${result.stderr}'.trim(),
        result.exitCode,
      );
    }
    return;
  }

  // Linux / BSD desktop.
  final result = await Process.run('xdg-open', [localPath]);
  if (result.exitCode != 0) {
    throw ProcessException(
      'xdg-open',
      [localPath],
      '${result.stderr}'.trim(),
      result.exitCode,
    );
  }
}

/// Reveals [localPath] in Finder / Explorer / the Linux file manager.
Future<void> revealLocalFileInFileManager(String localPath) async {
  if (!isDesktopPlatform) return;
  if (defaultTargetPlatform == TargetPlatform.macOS) {
    await Process.run('open', ['-R', localPath]);
    return;
  }
  if (defaultTargetPlatform == TargetPlatform.windows) {
    await Process.run('explorer', ['/select,$localPath']);
    return;
  }
  await Process.run('xdg-open', [p.dirname(localPath)]);
}

List<String> _splitCommandLine(String command) {
  final parts = <String>[];
  final current = StringBuffer();
  var inSingle = false;
  var inDouble = false;
  for (var i = 0; i < command.length; i++) {
    final ch = command[i];
    if (inDouble) {
      if (ch == '"') {
        inDouble = false;
      } else {
        current.write(ch);
      }
    } else if (inSingle) {
      if (ch == "'") {
        inSingle = false;
      } else {
        current.write(ch);
      }
    } else if (ch == '"') {
      inDouble = true;
    } else if (ch == "'") {
      inSingle = true;
    } else if (ch == ' ' || ch == '\t') {
      if (current.isNotEmpty) {
        parts.add(current.toString());
        current.clear();
      }
    } else {
      current.write(ch);
    }
  }
  if (current.isNotEmpty) {
    parts.add(current.toString());
  }
  return parts;
}

class _ActiveWatchHandle {
  _ActiveWatchHandle({required this.server, required this.subscription});

  final Server server;
  final StreamSubscription<WatchEvent> subscription;
  Timer? debounceTimer;
  var uploading = false;
  var pendingResync = false;
  var disposed = false;
}

/// Manages local temp mirrors, filesystem watchers, and remote auto-sync for
/// files opened in external desktop editors.
class ExternalFileSyncNotifier
    extends Notifier<Map<String, ExternalEditSession>> {
  ExternalFileSyncNotifier({
    ExternalEditorLauncher? launcher,
    ExternalRemoteClientOpener? clientOpener,
    ExternalMirrorRootProvider? mirrorRootProvider,
    this.debounceDuration = const Duration(milliseconds: 450),
  }) : _launcher = launcher ?? launchLocalFileInExternalEditor,
       _clientOpenerOverride = clientOpener,
       _mirrorRootProvider = mirrorRootProvider ?? _defaultMirrorRoot;

  final ExternalEditorLauncher _launcher;
  final ExternalRemoteClientOpener? _clientOpenerOverride;
  final ExternalMirrorRootProvider _mirrorRootProvider;
  final Duration debounceDuration;

  final Map<String, _ActiveWatchHandle> _handles = {};
  final StreamController<ExternalFileSyncedEvent> _syncedEvents =
      StreamController<ExternalFileSyncedEvent>.broadcast();

  /// Broadcast stream of completed external-to-remote syncs.
  Stream<ExternalFileSyncedEvent> get syncedEvents => _syncedEvents.stream;

  @override
  Map<String, ExternalEditSession> build() {
    ref.onDispose(() {
      unawaited(_disposeAll());
    });
    return const {};
  }

  static Future<Directory> _defaultMirrorRoot() async {
    final temp = await getTemporaryDirectory();
    final dir = Directory(p.join(temp.path, 'maidkit_external'));
    if (!await dir.exists()) {
      await dir.create(recursive: true);
    }
    return dir;
  }

  Future<RemoteFileClient> _openClient(Server server) {
    final override = _clientOpenerOverride;
    if (override != null) return override(server);
    return resolveRemoteFileClient(
      manager: ref.read(connectionManagerProvider),
      registry: ref.read(maidCafeSessionRegistryProvider),
      server: server,
      daemonAllowed: kIsWeb,
    );
  }

  /// Downloads [remotePath] (or writes [initialBytes] when provided), starts
  /// watching the local mirror for changes, and opens it in an external editor.
  ///
  /// If a watch session for `(server.id, remotePath)` is already active,
  /// re-launches the external editor on the existing mirror file.
  Future<ExternalEditSession> openAndWatch({
    required Server server,
    required String remotePath,
    required String fileName,
    String? editorCommand,
    List<int>? initialBytes,
  }) async {
    final key = externalEditSessionKey(server.id, remotePath);
    final existing = state[key];
    if (existing != null && existing.isActive && _handles.containsKey(key)) {
      final cmd =
          editorCommand ??
          (await loadExternalEditorConfig()).effectiveCommand();
      await _launcher(existing.localPath, editorCommand: cmd);
      return existing;
    }

    final root = await _mirrorRootProvider();
    final pathHash = sha256
        .convert(utf8.encode(remotePath))
        .toString()
        .substring(0, 12);
    final safeName = _sanitizeFileName(fileName);
    final mirrorDir = Directory(p.join(root.path, '${server.id}_$pathHash'));
    if (!await mirrorDir.exists()) {
      await mirrorDir.create(recursive: true);
    }
    final localPath = p.join(mirrorDir.path, safeName);

    final downloading = ExternalEditSession(
      key: key,
      serverId: server.id,
      serverName: server.name,
      remotePath: remotePath,
      fileName: fileName,
      localPath: localPath,
      mirrorDirPath: mirrorDir.path,
      status: ExternalSyncStatus.downloading,
      lastSyncedHash: '',
    );
    _putSession(downloading);

    try {
      final bytes =
          initialBytes ?? await _downloadRemoteBytes(server, remotePath);
      await File(localPath).writeAsBytes(bytes, flush: true);
      final hash = _hashBytes(bytes);

      final watcher = DirectoryWatcher(mirrorDir.path);
      final subscription = watcher.events.listen((event) {
        if (p.basename(event.path) != safeName) return;
        if (event.type == ChangeType.REMOVE) return;
        _scheduleUpload(key);
      });

      _handles[key] = _ActiveWatchHandle(
        server: server,
        subscription: subscription,
      );

      final watching = downloading.copyWith(
        status: ExternalSyncStatus.watching,
        lastSyncedHash: hash,
        clearError: true,
      );
      _putSession(watching);

      final cmd =
          editorCommand ??
          (await loadExternalEditorConfig()).effectiveCommand();
      await _launcher(localPath, editorCommand: cmd);
      return state[key] ?? watching;
    } catch (error) {
      await _cleanupHandle(key);
      _putSession(
        downloading.copyWith(
          status: ExternalSyncStatus.error,
          lastError: '$error',
        ),
      );
      rethrow;
    }
  }

  /// Updates the local mirror when the user saves inside MaidKit's built-in
  /// editor, suppressing an echo upload.
  Future<void> syncFromInAppSave({
    required int serverId,
    required String remotePath,
    required List<int> bytes,
  }) async {
    final key = externalEditSessionKey(serverId, remotePath);
    final session = state[key];
    if (session == null || !session.isActive) return;

    final hash = _hashBytes(bytes);
    _putSession(session.copyWith(lastSyncedHash: hash));
    try {
      await File(session.localPath).writeAsBytes(bytes, flush: true);
    } catch (_) {
      // Best effort: the remote save already succeeded.
    }
  }

  /// Re-opens the mirrored local file in the external editor.
  Future<void> relaunchEditor(String key, {String? editorCommand}) async {
    final session = state[key];
    if (session == null || !session.isActive) return;
    final cmd =
        editorCommand ?? (await loadExternalEditorConfig()).effectiveCommand();
    await _launcher(session.localPath, editorCommand: cmd);
  }

  /// Forces an immediate check & upload of the local mirror file.
  Future<void> forceSyncNow(String key) async {
    await _uploadIfChanged(key, force: true);
  }

  /// Stops watching [key] and removes its temporary mirror directory.
  Future<void> stopSession(String key, {bool deleteMirror = true}) async {
    final session = state[key];
    await _cleanupHandle(key);
    final next = Map<String, ExternalEditSession>.from(state)..remove(key);
    state = next;

    if (deleteMirror && session != null) {
      try {
        final dir = Directory(session.mirrorDirPath);
        if (await dir.exists()) {
          await dir.delete(recursive: true);
        }
      } catch (_) {
        // Ignore cleanup errors on locked files (e.g. Windows).
      }
    }
  }

  void _scheduleUpload(String key) {
    final handle = _handles[key];
    if (handle == null || handle.disposed) return;
    handle.debounceTimer?.cancel();
    handle.debounceTimer = Timer(debounceDuration, () {
      unawaited(_uploadIfChanged(key));
    });
  }

  Future<void> _uploadIfChanged(String key, {bool force = false}) async {
    final handle = _handles[key];
    final session = state[key];
    if (handle == null || handle.disposed || session == null) return;

    if (handle.uploading) {
      handle.pendingResync = true;
      return;
    }

    final localFile = File(session.localPath);
    if (!await localFile.exists()) return;

    List<int> bytes;
    try {
      bytes = await localFile.readAsBytes();
    } catch (_) {
      // File may be mid-rename or temporarily locked on Windows; retry once.
      await Future<void>.delayed(const Duration(milliseconds: 150));
      if (handle.disposed || !await localFile.exists()) return;
      bytes = await localFile.readAsBytes();
    }

    final hash = _hashBytes(bytes);
    if (!force && hash == session.lastSyncedHash) {
      return;
    }

    handle.uploading = true;
    _putSession(
      session.copyWith(status: ExternalSyncStatus.syncing, clearError: true),
    );

    try {
      await _uploadRemoteBytes(handle.server, session.remotePath, bytes);
      if (handle.disposed) return;
      final now = DateTime.now();
      final current = state[key] ?? session;
      _putSession(
        current.copyWith(
          status: ExternalSyncStatus.synced,
          lastSyncedHash: hash,
          lastSyncedAt: now,
          syncCount: current.syncCount + 1,
          clearError: true,
        ),
      );
      if (!_syncedEvents.isClosed) {
        _syncedEvents.add(
          ExternalFileSyncedEvent(
            key: key,
            serverId: session.serverId,
            remotePath: session.remotePath,
            bytes: bytes,
            syncedAt: now,
          ),
        );
      }
    } catch (error) {
      if (handle.disposed) return;
      final current = state[key] ?? session;
      _putSession(
        current.copyWith(status: ExternalSyncStatus.error, lastError: '$error'),
      );
    } finally {
      handle.uploading = false;
      if (handle.pendingResync && !handle.disposed) {
        handle.pendingResync = false;
        unawaited(_uploadIfChanged(key));
      }
    }
  }

  Future<List<int>> _downloadRemoteBytes(
    Server server,
    String remotePath,
  ) async {
    final client = await _openClient(server);
    final file = await client.open(remotePath, mode: SftpFileOpenMode.read);
    try {
      return await file.readBytes();
    } finally {
      await file.close();
    }
  }

  Future<void> _uploadRemoteBytes(
    Server server,
    String remotePath,
    List<int> bytes,
  ) async {
    final client = await _openClient(server);
    final file = await client.open(
      remotePath,
      mode:
          SftpFileOpenMode.write |
          SftpFileOpenMode.create |
          SftpFileOpenMode.truncate,
    );
    try {
      await file.writeBytes(bytes);
    } finally {
      await file.close();
    }
  }

  void _putSession(ExternalEditSession session) {
    state = {...state, session.key: session};
  }

  Future<void> _cleanupHandle(String key) async {
    final handle = _handles.remove(key);
    if (handle == null) return;
    handle.disposed = true;
    handle.debounceTimer?.cancel();
    await handle.subscription.cancel();
  }

  Future<void> _disposeAll() async {
    final keys = _handles.keys.toList(growable: false);
    for (final key in keys) {
      await _cleanupHandle(key);
    }
    if (!_syncedEvents.isClosed) {
      await _syncedEvents.close();
    }
  }
}

String _hashBytes(List<int> bytes) => sha256.convert(bytes).toString();

String _sanitizeFileName(String name) {
  final base = p.basename(name);
  final cleaned = base.replaceAll(RegExp(r'[<>:"/\\|?*\x00-\x1F]'), '_');
  return cleaned.isEmpty ? 'file' : cleaned;
}

final externalFileSyncProvider =
    NotifierProvider<
      ExternalFileSyncNotifier,
      Map<String, ExternalEditSession>
    >(ExternalFileSyncNotifier.new);
