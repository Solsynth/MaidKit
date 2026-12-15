import 'dart:async';
import 'dart:typed_data';

import 'package:dartssh2/dartssh2.dart';

import 'package:maid_kit/shared/presentation/task_progress.dart';

/// SFTP `SSH_FXP_WRITE` payload size. Matches OpenSSH's `DEFAULT_COPY_BUFLEN`
/// (32 KiB, the safe floor every SFTP v3 server accepts) — double dartssh2's
/// 16 KiB default, halving per-packet framing and ACK overhead.
const int kSftpWriteChunkSize = 32 * 1024;

/// Maximum unacknowledged SFTP write requests kept in flight at once. Matches
/// OpenSSH's `DEFAULT_NUM_REQUESTS` (64 × 32 KiB = 2 MiB on the wire, which
/// fills dartssh2's 2 MiB SSH channel window without stalling between chunks).
const int kSftpWriteMaxPendingRequests = 64;

/// SFTP `SSH_FXP_READ` chunk size for streaming downloads.
const int kSftpReadChunkSize = 64 * 1024;

/// Maximum unacknowledged SFTP read requests kept in flight at once
/// (32 × 64 KiB = 2 MiB in flight, matching the SSH channel window).
const int kSftpReadMaxPendingRequests = 32;

/// The remote filesystem operations MaidKit's file surfaces need, independent
/// of the transport that provides them.
///
/// Two transports implement this: SFTP over an SSH session
/// ([SftpRemoteFileClient]) and the MaidCafe daemon's file API
/// (`MaidCafeRemoteFileClient`). The method names, parameters and model types
/// deliberately mirror `SftpClient` so the file manager, the editor and the
/// file picker are written once and work on either — a browser build has no
/// SSH, and a native build keeps using SFTP.
///
/// The model types are dartssh2's (`SftpName`, `SftpFileAttrs`,
/// `SftpFileOpenMode`). They are plain data classes, so constructing them from
/// the daemon's JSON is what lets both transports present identical listings to
/// the UI without a second set of widget-facing types.
abstract class RemoteFileClient {
  /// Resolves [path] to an absolute path. A relative path resolves against the
  /// session's starting directory: the SSH account's home for SFTP, the first
  /// configured root for the daemon API.
  Future<String> absolute(String path);

  /// Lists [path]. A directory is not listed recursively.
  Future<List<SftpName>> listdir(String path);

  /// Reads the attributes of [path]. With [followLink] false a symbolic link is
  /// described itself rather than resolved.
  Future<SftpFileAttrs> stat(String path, {bool followLink = true});

  /// Removes a file or a symbolic link.
  Future<void> remove(String path);

  /// Removes an empty directory.
  Future<void> rmdir(String path);

  /// Creates one directory.
  Future<void> mkdir(String path);

  /// Renames [oldPath] to [newPath] within the same filesystem.
  Future<void> rename(String oldPath, String newPath);

  /// Opens [path] for reading or writing.
  Future<RemoteFile> open(
    String path, {
    SftpFileOpenMode mode = SftpFileOpenMode.read,
  });

  /// Releases the transport. Idempotent.
  ///
  /// Graceful: an in-flight request is expected to finish first. A transfer
  /// whose server stopped answering cannot wait for that, so it calls
  /// [abort] instead.
  Future<void> close();

  /// Drops the transport now, failing whatever is still waiting on it.
  ///
  /// A peer that stops replying leaves an SFTP read awaiting a reply that
  /// never comes, and nothing above this layer can time it out without the
  /// underlying handle being torn down. [abort] does exactly that, so the
  /// waiting call reports an error instead of parking the transfer forever.
  /// The client is unusable afterwards; open a new one to keep browsing.
  Future<void> abort();
}

/// One open remote file.
///
/// The API is the subset of `SftpFile` the file surfaces use, so an open call
/// site reads the same on either transport.
abstract class RemoteFile {
  /// Reads the whole file. Bounded by the transport's own limits; the editor
  /// refuses a file over its editable size before calling this.
  Future<List<int>> readBytes();

  /// Streams the file in chunks, for transfers rather than whole-file reads.
  ///
  /// [length] bounds how much is read (the rest of the file when null), which
  /// is what a caller copying a known size passes; [offset] starts elsewhere
  /// than the beginning. The parameters mirror `SftpFile.read` so a call site
  /// reads identically on either transport.
  Stream<List<int>> read({
    int? length,
    int offset = 0,
    void Function(int bytesRead)? onProgress,
    int chunkSize = kSftpReadChunkSize,
    int maxPendingRequests = kSftpReadMaxPendingRequests,
  });

  /// Writes [data] at [offset], which defaults to the start of the file.
  ///
  /// A transport that writes the whole file at once (the daemon API) accepts
  /// only a sequential offset — the current end of what has been written — so a
  /// caller streaming chunks passes the running byte count, exactly as it would
  /// to SFTP.
  Future<void> writeBytes(List<int> data, {int offset = 0});

  /// Streams [stream] into the file starting at [offset], pipelining writes
  /// across chunks where the transport supports it.
  ///
  /// Calling [writeBytes] in a loop over disk chunks drains every in-flight
  /// ACK between chunks, capping SFTP throughput to one chunk per round trip.
  /// [write] keeps up to [maxPendingRequests] packets of [chunkSize] bytes on
  /// the wire continuously, pausing and aborting cooperatively through
  /// [control]. [onProgress] receives the cumulative bytes acknowledged so far.
  Future<void> write(
    Stream<List<int>> stream, {
    int offset = 0,
    void Function(int bytesWritten)? onProgress,
    int chunkSize = kSftpWriteChunkSize,
    int maxPendingRequests = kSftpWriteMaxPendingRequests,
    TaskControl? control,
  });

  /// Writes everything buffered so far and releases the handle. A write handle
  /// that is never closed on a transport that buffers (the daemon API) has its
  /// content discarded, so callers must close in a `finally`.
  Future<void> close();
}

/// Raised when a remote read produces nothing for too long.
///
/// A peer that stops answering leaves an SFTP request parked with no timeout
/// of its own, so a transfer would wait forever instead of failing. Surfaces
/// report this as a broken transfer rather than a failed destination.
class RemoteTransferStalled implements Exception {
  const RemoteTransferStalled(this.detail);

  final String detail;

  @override
  String toString() => 'The server stopped sending data: $detail';
}

/// Whether a listing entry resolves to a directory.
bool isRemoteDirectoryEntry(SftpFileAttrs listed, {SftpFileAttrs? followed}) {
  return listed.isDirectory ||
      (listed.isSymbolicLink && followed?.isDirectory == true);
}

/// Whether a listing entry resolves to a regular file.
bool isRemoteFileEntry(SftpFileAttrs listed, {SftpFileAttrs? followed}) {
  return listed.isFile || (listed.isSymbolicLink && followed?.isFile == true);
}

/// [RemoteFileClient] over an SFTP session.
///
/// A thin delegation: the point is that the call sites above this file speak
/// [RemoteFileClient], not that SFTP behaves differently. Nothing here holds
/// state, so [close] delegates to the underlying client, which the connection
/// manager owns (closing it twice is already safe there).
class SftpRemoteFileClient implements RemoteFileClient {
  SftpRemoteFileClient(this._sftp, {this.startDirectory = '.'});

  final SftpClient _sftp;

  /// The directory a relative path resolves against. SFTP resolves `.` itself,
  /// server-side, so the default performs no work.
  final String startDirectory;

  @override
  Future<String> absolute(String path) => _sftp.absolute(path);

  @override
  Future<List<SftpName>> listdir(String path) => _sftp.listdir(path);

  @override
  Future<SftpFileAttrs> stat(String path, {bool followLink = true}) =>
      _sftp.stat(path, followLink: followLink);

  @override
  Future<void> remove(String path) => _sftp.remove(path);

  @override
  Future<void> rmdir(String path) => _sftp.rmdir(path);

  @override
  Future<void> mkdir(String path) => _sftp.mkdir(path);

  @override
  Future<void> rename(String oldPath, String newPath) =>
      _sftp.rename(oldPath, newPath);

  @override
  Future<RemoteFile> open(
    String path, {
    SftpFileOpenMode mode = SftpFileOpenMode.read,
  }) async {
    final file = await _sftp.open(path, mode: mode);
    return _SftpRemoteFile(file, writable: _isWritable(mode));
  }

  @override
  Future<void> close() => _sftp.close();

  @override
  Future<void> abort() async {
    // Closing fails every pending request with an abort error, which is what
    // releases a read the server stopped answering.
    await _sftp.close();
  }
}

/// Whether [mode] opens the file for writing, which decides whether [RemoteFile]
/// exposes the streaming write path.
bool _isWritable(SftpFileOpenMode mode) =>
    (mode.flag & SftpFileOpenMode.write.flag) != 0 ||
    (mode.flag & SftpFileOpenMode.append.flag) != 0;

class _SftpRemoteFile implements RemoteFile {
  _SftpRemoteFile(this._file, {required this.writable});

  final SftpFile _file;
  final bool writable;

  @override
  Future<List<int>> readBytes() => _file.readBytes();

  @override
  Stream<List<int>> read({
    int? length,
    int offset = 0,
    void Function(int bytesRead)? onProgress,
    int chunkSize = kSftpReadChunkSize,
    int maxPendingRequests = kSftpReadMaxPendingRequests,
  }) => _file.read(
    length: length,
    offset: offset,
    onProgress: onProgress,
    chunkSize: chunkSize,
    maxPendingRequests: maxPendingRequests,
  );

  @override
  Future<void> writeBytes(List<int> data, {int offset = 0}) => _file.writeBytes(
    data is Uint8List ? data : Uint8List.fromList(data),
    offset: offset,
    chunkSize: kSftpWriteChunkSize,
    maxPendingRequests: kSftpWriteMaxPendingRequests,
  );

  @override
  Future<void> write(
    Stream<List<int>> stream, {
    int offset = 0,
    void Function(int bytesWritten)? onProgress,
    int chunkSize = kSftpWriteChunkSize,
    int maxPendingRequests = kSftpWriteMaxPendingRequests,
    TaskControl? control,
  }) async {
    await control?.waitIfPaused();
    final byteStream = _toNonEmptyUint8Stream(stream);
    final writer = _file.write(
      byteStream,
      offset: offset,
      onProgress: onProgress,
      chunkSize: chunkSize,
      maxPendingRequests: maxPendingRequests,
    );
    void onPauseChanged(bool paused) {
      if (paused) {
        writer.pause();
      } else {
        writer.resume();
      }
    }

    if (control != null) {
      control.addPauseListener(onPauseChanged);
      if (control.isPaused) writer.pause();
      unawaited(control.cancelled.then((_) => unawaited(writer.abort())));
    }
    try {
      await writer.done;
    } finally {
      control?.removePauseListener(onPauseChanged);
    }
    control?.throwIfCancelled();
  }

  @override
  Future<void> close() => _file.close();
}

/// Adapts [stream] for `SftpFile.write` without copying chunks that are already
/// [Uint8List]s, dropping empty chunks that `SftpFileWriter` would reject as a
/// zero-sized write.
Stream<Uint8List> _toNonEmptyUint8Stream(Stream<List<int>> stream) async* {
  await for (final chunk in stream) {
    if (chunk.isEmpty) continue;
    yield chunk is Uint8List ? chunk : Uint8List.fromList(chunk);
  }
}
