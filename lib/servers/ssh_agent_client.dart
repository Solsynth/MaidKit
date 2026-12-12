import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:dartssh2/dartssh2.dart';
import 'package:flutter/foundation.dart' show kIsWeb;

/// Raised when the local OpenSSH agent cannot answer a request.
class SshAgentException implements Exception {
  const SshAgentException(this.message);

  final String message;

  @override
  String toString() => message;
}

/// The agent socket is missing or unreachable.
class SshAgentUnavailableException extends SshAgentException {
  const SshAgentUnavailableException(super.message);
}

/// The agent is running but does not hold the key a credential names.
class SshAgentKeyUnavailableException extends SshAgentException {
  const SshAgentKeyUnavailableException(super.message);
}

/// One identity the agent is willing to sign with.
class SshAgentIdentity {
  const SshAgentIdentity({required this.publicKey, required this.comment});

  /// The key blob in SSH wire format (`string algorithm`, `string key`).
  final Uint8List publicKey;

  /// The comment stored beside the key in the agent.
  final String comment;

  String get algorithm => SSHHostKey.getType(publicKey);

  /// The `SHA256:…` fingerprint `ssh-add -l` prints for this key.
  String get fingerprint {
    final digest = sha256.convert(publicKey).bytes;
    return 'SHA256:${base64.encode(digest).replaceAll('=', '')}';
  }

  String get label => comment.isEmpty ? algorithm : '$comment · $algorithm';
}

/// Speaks the OpenSSH agent protocol (`PROTOCOL.agent`) over the local agent
/// socket.
///
/// Signing happens inside the agent, so a FIDO2 `sk-*` key never enters the
/// app: each signature is produced after the token's own touch/PIN prompt.
class SshAgentClient {
  const SshAgentClient({this.socketPath});

  /// An explicit agent socket, or null to read `SSH_AUTH_SOCK`.
  final String? socketPath;

  /// Windows OpenSSH exposes its agent through a named pipe, and mobile
  /// platforms run no agent, so this is offered where the socket is standard.
  static bool get isSupported =>
      !kIsWeb && (Platform.isMacOS || Platform.isLinux);

  static const _identityTimeout = Duration(seconds: 5);
  static const _signTimeout = Duration(minutes: 2);
  static const _maxFrameLength = 1 << 20;
  static const _requestIdentities = 11;
  static const _identitiesAnswer = 12;
  static const _signRequest = 13;
  static const _signResponse = 14;
  static const _failure = 5;

  /// The keys the agent currently holds, in the order it lists them.
  Future<List<SshAgentIdentity>> identities() async {
    final response = await _exchange(const [
      _requestIdentities,
    ], _identityTimeout);
    final reader = _AgentReader(response);
    if (reader.readByte() != _identitiesAnswer) {
      throw const SshAgentException(
        'The SSH agent returned an unexpected identities response.',
      );
    }
    final count = reader.readUint32();
    final identities = <SshAgentIdentity>[];
    for (var index = 0; index < count; index++) {
      identities.add(
        SshAgentIdentity(
          publicKey: reader.readString(),
          comment: utf8.decode(reader.readString(), allowMalformed: true),
        ),
      );
    }
    return identities;
  }

  /// Resolves [publicKey] to a signer backed by the agent.
  ///
  /// The agent is asked for its identities first so a key that is no longer
  /// loaded fails with a clear message instead of a signing timeout.
  Future<SSHIdentity> identityFor(Uint8List publicKey) async {
    final wanted = SshAgentIdentity(publicKey: publicKey, comment: '');
    for (final identity in await identities()) {
      if (_sameBytes(identity.publicKey, publicKey)) {
        return _signer(identity);
      }
    }
    throw SshAgentKeyUnavailableException(
      'The SSH agent does not hold ${wanted.fingerprint}. '
      'Add the key with ssh-add, then reconnect.',
    );
  }

  /// Signs [data] with the agent-held [publicKey].
  Future<Uint8List> sign(Uint8List publicKey, Uint8List data) async {
    final algorithm = SSHHostKey.getType(publicKey);
    // A userauth request may name rsa-sha2-* while the key blob stays ssh-rsa;
    // the agent needs the matching flag to produce that signature.
    final flags = algorithm == 'ssh-rsa' ? _agentRsaSha256 : 0;
    final request = _AgentWriter()
      ..writeByte(_signRequest)
      ..writeString(publicKey)
      ..writeString(data)
      ..writeUint32(flags);
    final response = await _exchange(request.takeBytes(), _signTimeout);
    final reader = _AgentReader(response);
    final type = reader.readByte();
    if (type == _failure) {
      throw const SshAgentException(
        'The SSH agent refused to sign. Confirm the key is unlocked and try again.',
      );
    }
    if (type != _signResponse) {
      throw const SshAgentException(
        'The SSH agent returned an unexpected signature response.',
      );
    }
    return reader.readString();
  }

  SSHIdentity _signer(SshAgentIdentity identity) {
    final type = identity.algorithm == 'ssh-rsa'
        ? 'rsa-sha2-256'
        : identity.algorithm;
    return SSHIdentity.custom(
      type: type,
      publicKey: SSHRawHostKey(identity.publicKey),
      comment: identity.comment,
      // Probing avoids a touch prompt for a key the server would reject.
      shouldProbe: true,
      signer: (data) async =>
          SSHRawSignature(await sign(identity.publicKey, data)),
    );
  }

  Future<Uint8List> _exchange(List<int> request, Duration timeout) async {
    if (!isSupported) {
      throw const SshAgentUnavailableException(
        'SSH agent keys are available on macOS and Linux.',
      );
    }
    final path = await _socketPath();
    final Socket socket;
    try {
      socket = await Socket.connect(
        InternetAddress(path, type: InternetAddressType.unix),
        0,
        timeout: const Duration(seconds: 5),
      );
    } on SocketException catch (error) {
      throw SshAgentUnavailableException(
        'Could not reach the SSH agent at $path: ${error.message}',
      );
    }
    try {
      socket.add(_frame(request));
      await socket.flush();
      return await _readFrame(socket).timeout(timeout);
    } on TimeoutException {
      throw const SshAgentException(
        'The SSH agent did not respond. Confirm the request on your security key and try again.',
      );
    } on SocketException catch (error) {
      throw SshAgentUnavailableException(
        'The SSH agent connection failed: ${error.message}',
      );
    } finally {
      socket.destroy();
    }
  }

  Future<String> _socketPath() async {
    final configured = socketPath;
    if (configured != null && configured.isNotEmpty) return configured;
    final environment = Platform.environment['SSH_AUTH_SOCK'];
    if (environment != null && environment.isNotEmpty) return environment;
    // A GUI app started by the Finder inherits launchd's environment, where
    // the agent socket may still be registered instead of exported.
    if (Platform.isMacOS) {
      try {
        final result = await Process.run('launchctl', [
          'getenv',
          'SSH_AUTH_SOCK',
        ]);
        if (result.exitCode == 0) {
          final value = '${result.stdout}'.trim();
          if (value.isNotEmpty) return value;
        }
      } on ProcessException {
        // Fall through to the actionable error below.
      }
    }
    throw const SshAgentUnavailableException(
      'No SSH agent was found. Start ssh-agent and add a key with ssh-add, then try again.',
    );
  }

  static Uint8List _frame(List<int> payload) {
    final framed = BytesBuilder()
      ..add((ByteData(4)..setUint32(0, payload.length)).buffer.asUint8List())
      ..add(payload);
    return framed.takeBytes();
  }

  static Future<Uint8List> _readFrame(Socket socket) async {
    final iterator = StreamIterator<Uint8List>(socket);
    final buffer = <int>[];
    try {
      while (true) {
        if (buffer.length >= 4) {
          final length =
              (buffer[0] << 24) |
              (buffer[1] << 16) |
              (buffer[2] << 8) |
              buffer[3];
          if (length > _maxFrameLength) {
            throw const SshAgentException(
              'The SSH agent sent an oversized response.',
            );
          }
          if (buffer.length >= 4 + length) {
            return Uint8List.fromList(buffer.sublist(4, 4 + length));
          }
        }
        if (!await iterator.moveNext()) {
          throw const SshAgentException(
            'The SSH agent closed the connection before answering.',
          );
        }
        buffer.addAll(iterator.current);
      }
    } finally {
      await iterator.cancel();
    }
  }

  static bool _sameBytes(List<int> left, List<int> right) {
    if (left.length != right.length) return false;
    for (var index = 0; index < left.length; index++) {
      if (left[index] != right[index]) return false;
    }
    return true;
  }
}

const _agentRsaSha256 = 2;

class _AgentWriter {
  final _bytes = BytesBuilder();

  void writeByte(int value) => _bytes.addByte(value);

  void writeUint32(int value) =>
      _bytes.add((ByteData(4)..setUint32(0, value)).buffer.asUint8List());

  void writeString(List<int> value) {
    writeUint32(value.length);
    _bytes.add(value);
  }

  Uint8List takeBytes() => _bytes.takeBytes();
}

class _AgentReader {
  _AgentReader(this._bytes);

  final Uint8List _bytes;
  var _offset = 0;

  int readByte() {
    if (_offset >= _bytes.length) throw _truncated;
    return _bytes[_offset++];
  }

  int readUint32() {
    if (_offset + 4 > _bytes.length) throw _truncated;
    final value =
        (_bytes[_offset] << 24) |
        (_bytes[_offset + 1] << 16) |
        (_bytes[_offset + 2] << 8) |
        _bytes[_offset + 3];
    _offset += 4;
    return value;
  }

  Uint8List readString() {
    final length = readUint32();
    if (_offset + length > _bytes.length) throw _truncated;
    final value = Uint8List.fromList(_bytes.sublist(_offset, _offset + length));
    _offset += length;
    return value;
  }

  static const _truncated = SshAgentException(
    'The SSH agent sent a truncated response.',
  );
}
