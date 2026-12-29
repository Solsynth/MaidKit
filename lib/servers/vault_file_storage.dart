import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';
import 'package:uuid/uuid.dart';

/// The single logical vault a browser session can use.
///
/// A browser has no filesystem and cannot switch vault files, so the entire
/// vault list is this one fixed entry. It is pure string identity: no method
/// resolves it against the filesystem, and its data always lives in the single
/// IndexedDB database named `maid_kit`.
const String webVaultPath = 'MaidKit vault';

/// Whether user-selected external vault locations can be retained.
bool get externalVaultsSupported =>
    !kIsWeb && !Platform.isAndroid && !Platform.isIOS && !Platform.isMacOS;

/// Whether the locked vault gate can offer importing another vault file.
///
/// Import copies the picked file into managed storage, which every native
/// platform supports; a browser has no filesystem to copy from.
bool get vaultFileImportSupported => !kIsWeb;

/// Owns vault database files after they have been selected or created by the
/// user.
///
/// Internal vaults use application support. External managed vaults remain in
/// the user-selected folder so file synchronization tools can see the file.
/// The user-selected folder is unavailable to the managed vault flow on iOS,
/// macOS, and Android because the required file permission is not retained.
class VaultFileStorage {
  static const _directoryName = 'vaults';
  static const _extension = '.maidkit';
  final Uuid _uuid = const Uuid();
  final Set<String> _managedPaths = {};

  /// Canonical absolute form of [path] for vault identity and dedupe.
  ///
  /// Dart string concatenation, path_provider, and directory listings can
  /// spell the same Windows file with mixed separators (`C:/a/x.maidkit` vs
  /// `C:\a\x.maidkit`); folding '/' to the native '\' makes exact string
  /// comparison trustworthy. Other platforms have a single separator, so
  /// `File.absolute` is already canonical.
  ///
  /// In a browser there is no `File`, so [path] is returned unchanged; the web
  /// vault is pure string identity and is never resolved against a filesystem.
  String normalizePath(String path) {
    if (kIsWeb) return path;
    final absolute = File(path).absolute.path;
    return Platform.isWindows ? absolute.replaceAll('/', r'\') : absolute;
  }

  /// Whether two paths denote the same vault file.
  ///
  /// Windows filesystems compare case-insensitively, so equality folds case
  /// there; other platforms compare exactly.
  bool samePath(String a, String b) {
    final normalizedA = normalizePath(a);
    final normalizedB = normalizePath(b);
    if (kIsWeb || !Platform.isWindows) return normalizedA == normalizedB;
    return normalizedA.toLowerCase() == normalizedB.toLowerCase();
  }

  /// Returns the stable identity used for keychain and cloud-sync entries.
  ///
  /// Internal vaults are identified by their generated filename rather than
  /// the absolute iOS sandbox path. External vaults retain their path because
  /// two external files may legitimately have the same filename. A browser
  /// always has the single [webVaultPath], so persisted references, keychain
  /// entries and cloud-sync identities all agree on it.
  String vaultId(String path) {
    if (kIsWeb) return webVaultPath;
    final normalized = normalizePath(path);
    return _managedPaths.any((managed) => samePath(managed, normalized))
        ? fileName(path)
        : path;
  }

  /// Converts a runtime path into the value safe to persist in preferences.
  ///
  /// Internal vaults need only their filename: iOS can change the application
  /// container prefix when installing an update. A browser has exactly one
  /// vault, so [webVaultPath] is always the persisted reference.
  Future<String> persistentPath(String path) async {
    if (kIsWeb) return webVaultPath;
    final normalized = normalizePath(path);
    return await isExternalPath(normalized) ? normalized : fileName(normalized);
  }

  /// Resolves a persisted vault reference against the current app container.
  ///
  /// Older versions persisted absolute paths. If such a path is stale after an
  /// iOS update, its filename still identifies the managed vault file. A
  /// browser always has the one vault, so any non-empty reference is it.
  Future<String?> resolvePersistedPath(String value) async {
    if (kIsWeb) return value.isEmpty ? null : webVaultPath;
    final hasSeparator = value.contains('/') || value.contains('\\');
    if (!hasSeparator && _isVaultFile(value)) {
      final directory = await _vaultDirectory();
      final managed = File('${directory.path}/$value');
      if (await managed.exists()) {
        final path = normalizePath(managed.absolute.path);
        await isExternalPath(path);
        return path;
      }
    }

    final candidate = File(value);
    if (await candidate.exists()) {
      final path = normalizePath(candidate.absolute.path);
      await isExternalPath(path);
      return path;
    }

    if (_isVaultFile(value)) {
      final directory = await _vaultDirectory();
      final managed = File('${directory.path}/${fileName(value)}');
      if (await managed.exists()) {
        final path = normalizePath(managed.absolute.path);
        await isExternalPath(path);
        return path;
      }
    }
    return null;
  }

  /// Lists internal vault files even when their preference entry was lost.
  ///
  /// This recovers files left behind by the pre-fix startup path, which
  /// discarded stale absolute-path preferences after an iOS update. A browser
  /// has no vault files; it reports the single logical vault instead.
  Future<List<String>> managedVaultPaths() async {
    if (kIsWeb) return const [webVaultPath];
    final directory = await _vaultDirectory();
    final paths = <String>[];
    await for (final entity in directory.list()) {
      if (entity is File && _isVaultFile(entity.path)) {
        final path = normalizePath(entity.path);
        await isExternalPath(path);
        paths.add(path);
      }
    }
    paths.sort();
    return paths;
  }

  /// Creates a new vault file in [directoryPath].
  ///
  /// A null [directoryPath] uses MaidKit's private application-support
  /// storage. External managed vault flows pass the user's selected folder.
  /// A browser cannot create files, so it reports the single logical vault.
  Future<String> createVaultPath({String? name, String? directoryPath}) async {
    if (kIsWeb) return webVaultPath;
    if (directoryPath != null && !externalVaultsSupported) {
      throw FileSystemException(
        'External managed vaults are not supported on this platform.',
        directoryPath,
      );
    }
    final directory = directoryPath == null
        ? await _vaultDirectory()
        : await Directory(directoryPath).create(recursive: true);
    final stem = _safeStem(fileName(name ?? 'MaidKit vault'));
    final path = normalizePath(
      '${directory.path}/$stem-${_uuid.v4()}$_extension',
    );
    if (directoryPath == null) _managedPaths.add(path);
    return path;
  }

  /// Copies a vault picked outside MaidKit into managed storage and returns
  /// its managed path.
  ///
  /// The copy lives under the application-support `vaults` folder, so the
  /// flow works on iOS, Android, and macOS, where a user-selected location
  /// cannot be retained as an external vault. The source file is left
  /// untouched, and a source already inside managed storage is returned
  /// unchanged. The caller is responsible for only opening trusted vault
  /// files.
  ///
  /// A browser has no file picker for vault files and cannot open external
  /// databases, so this is unavailable there.
  Future<String> importVault(String sourcePath) async {
    if (kIsWeb) {
      throw UnsupportedError(
        'Importing a vault file is not available in a browser.',
      );
    }
    final source = File(sourcePath);
    if (!await source.exists()) {
      throw FileSystemException('Vault file was not found.', sourcePath);
    }
    final path = normalizePath(source.absolute.path);
    final directory = await _vaultDirectory();
    if (isInDirectory(path, directory.path)) return path;
    final target = await createVaultPath(name: fileName(path));
    await source.copy(target);
    for (final suffix in const ['-wal', '-shm']) {
      final sidecar = File('${source.path}$suffix');
      if (await sidecar.exists()) await sidecar.copy('$target$suffix');
    }
    return target;
  }

  /// Moves a vault into [directoryPath], or private application-support
  /// storage when no directory is provided, and returns its new path.
  ///
  /// Copying the SQLite sidecars before deleting the source keeps this
  /// operation valid across volumes. Callers should close the active database
  /// before invoking this method. A browser has no files to move.
  Future<String> moveVault(
    String sourcePath, {
    String? directoryPath,
    String? name,
  }) async {
    if (kIsWeb) {
      throw UnsupportedError(
        'Moving a vault file is not available in a browser.',
      );
    }
    final source = File(sourcePath);
    if (!await source.exists()) {
      throw FileSystemException('Vault file was not found.', sourcePath);
    }
    final sourcePathNormalized = normalizePath(source.absolute.path);
    final target = await createVaultPath(
      name: name ?? fileName(sourcePathNormalized),
      directoryPath: directoryPath,
    );
    if (samePath(sourcePathNormalized, target)) {
      return sourcePathNormalized;
    }
    final targetFile = File(target);
    await source.copy(targetFile.path);
    for (final suffix in const ['-wal', '-shm']) {
      final sidecar = File('${source.path}$suffix');
      if (await sidecar.exists()) {
        await sidecar.copy('${targetFile.path}$suffix');
      }
    }
    await source.delete();
    for (final suffix in const ['-wal', '-shm']) {
      final sidecar = File('${source.path}$suffix');
      if (await sidecar.exists()) await sidecar.delete();
    }
    return targetFile.absolute.path;
  }

  /// Deletes a managed vault file. A browser's single vault lives in
  /// IndexedDB, which this layer cannot erase, so it is unavailable there.
  Future<void> deleteVault(String path) async {
    if (kIsWeb) {
      throw UnsupportedError(
        'Deleting a vault file is not available in a browser.',
      );
    }
    final file = File(path);
    if (!_isVaultFile(path) || !await file.exists()) {
      throw FileSystemException(
        'Only existing MaidKit vault files can be deleted.',
        path,
      );
    }
    await file.delete();
    for (final suffix in const ['-wal', '-shm']) {
      final sidecar = File('$path$suffix');
      if (await sidecar.exists()) await sidecar.delete();
    }
  }

  bool _isVaultFile(String path) {
    final lower = fileName(path).toLowerCase();
    return lower.endsWith('.maidkit') ||
        lower.endsWith('.sqlite') ||
        lower.endsWith('.db');
  }

  Future<Directory> _vaultDirectory() async {
    final support = await getApplicationSupportDirectory();
    return Directory('${support.path}/$_directoryName').create(recursive: true);
  }

  Future<bool> isExternalPath(String path) async {
    // The browser vault is neither inside nor outside a filesystem, and
    // callers treat an internal (false) vault as always supported.
    if (kIsWeb) return false;
    final support = await getApplicationSupportDirectory();
    final external = !isInDirectory(path, '${support.path}/$_directoryName');
    if (!external) _managedPaths.add(normalizePath(path));
    return external;
  }

  /// The final path segment, tolerating both '/' and '\' separators.
  ///
  /// Managed vault paths are built with '/' while path_provider and
  /// FilePicker may report native '\' paths on Windows, so splitting on
  /// [Platform.pathSeparator] alone would return the whole path there.
  String fileName(String path) => path.split(RegExp(r'[/\\]')).last;

  /// Whether [path] points inside [directory], tolerant of '/' and '\'
  /// separators and of a trailing separator on [directory].
  bool isInDirectory(String path, String directory) {
    final normalizedPath = path.replaceAll('\\', '/');
    final normalizedDirectory = directory
        .replaceAll('\\', '/')
        .replaceAll(RegExp(r'/+$'), '');
    return normalizedPath == normalizedDirectory ||
        normalizedPath.startsWith('$normalizedDirectory/');
  }

  String _safeStem(String value) {
    final withoutExtension = value.replaceFirst(RegExp(r'\.[^.]*$'), '');
    final sanitized = withoutExtension.replaceAll(
      RegExp(r'[^a-zA-Z0-9 _-]'),
      '_',
    );
    return sanitized.trim().isEmpty ? 'Vault' : sanitized.trim();
  }
}
