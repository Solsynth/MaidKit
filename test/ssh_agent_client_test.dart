import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:maid_kit/servers/server_models.dart';
import 'package:maid_kit/servers/ssh_agent_client.dart';

typedef _SignRequest = ({Uint8List publicKey, Uint8List data, int flags});

void main() {
  group('SshAgentClient', () {
    late Directory directory;
    late ServerSocket server;
    late String socketPath;
    late Uint8List ed25519Key;
    late Uint8List rsaKey;
    late Uint8List skKey;
    late List<_SignRequest> signRequests;

    setUp(() async {
      directory = await Directory.systemTemp.createTemp('maidkit_agent');
      socketPath = '${directory.path}/agent.sock';
      server = await ServerSocket.bind(
        InternetAddress(socketPath, type: InternetAddressType.unix),
        0,
      );
      ed25519Key = _publicKeyBlob(
        'ssh-ed25519',
        List<int>.generate(32, (index) => index),
      );
      rsaKey = _publicKeyBlob(
        'ssh-rsa',
        List<int>.generate(16, (index) => 0xff - index),
      );
      skKey = _publicKeyBlob(
        'sk-ssh-ed25519@openssh.com',
        List<int>.generate(32, (index) => 0x40 + index),
      );
      signRequests = [];
      unawaited(
        _serve(
          server,
          identities: [ed25519Key, rsaKey, skKey],
          log: signRequests,
        ),
      );
    });

    tearDown(() async {
      await server.close();
      await directory.delete(recursive: true);
    });

    SshAgentClient client() => SshAgentClient(socketPath: socketPath);

    test('lists identities with comments and fingerprints', () async {
      final identities = await client().identities();

      expect(identities, hasLength(3));
      expect(identities[0].algorithm, 'ssh-ed25519');
      expect(identities[0].comment, 'ssh-ed25519 · local');
      expect(
        identities[0].fingerprint,
        'SHA256:${base64.encode(sha256.convert(ed25519Key).bytes).replaceAll('=', '')}',
      );
      expect(identities[2].algorithm, 'sk-ssh-ed25519@openssh.com');
    });

    test('resolves an sk key to a signer the agent answers', () async {
      final identity = await client().identityFor(skKey);

      expect(identity.type, 'sk-ssh-ed25519@openssh.com');
      expect(identity.toPublicKey().encode(), skKey);
      final signature = await identity.sign(Uint8List.fromList([1, 2, 3]));

      expect(signRequests, hasLength(1));
      expect(signRequests.single.publicKey, skKey);
      expect(signRequests.single.data, [1, 2, 3]);
      expect(signRequests.single.flags, 0);
      expect(_signatureAlgorithm(signature.encode()), identity.type);
    });

    test('asks the agent for an rsa-sha2-256 signature', () async {
      final identity = await client().identityFor(rsaKey);

      expect(identity.type, 'rsa-sha2-256');
      await identity.sign(Uint8List(4));

      expect(signRequests.single.flags, 2);
    });

    test('reports a key the agent no longer holds', () async {
      final missing = _publicKeyBlob('ssh-ed25519', List<int>.filled(32, 7));

      await expectLater(
        client().identityFor(missing),
        throwsA(isA<SshAgentKeyUnavailableException>()),
      );
    });
  }, skip: SshAgentClient.isSupported ? null : 'requires a Unix socket');

  test('agent credentials round-trip and unknown types stay readable', () {
    final key = _publicKeyBlob('ssh-ed25519', List<int>.filled(32, 1));
    final encoded = ServerCredential.sshAgent(
      agentPublicKey: base64Encode(key),
      agentComment: 'yubikey',
    ).encode();
    final decoded = ServerCredential.decode(encoded);

    expect(decoded.type, CredentialType.sshAgent);
    expect(decoded.agentPublicKey, base64Encode(key));
    expect(decoded.agentComment, 'yubikey');
    expect(decoded.password, isNull);
    expect(decoded.privateKey, isNull);

    expect(
      ServerCredential.decode('{"type":"future-factor"}').type,
      CredentialType.none,
    );
  });
}

Future<void> _serve(
  ServerSocket server, {
  required List<Uint8List> identities,
  required List<_SignRequest> log,
}) async {
  await for (final socket in server) {
    unawaited(_handle(socket, identities: identities, log: log));
  }
}

Future<void> _handle(
  Socket socket, {
  required List<Uint8List> identities,
  required List<_SignRequest> log,
}) async {
  try {
    final request = _Reader(await _readFrame(socket));
    switch (request.readByte()) {
      case 11:
        final writer = _Writer()..writeByte(12);
        writer.writeUint32(identities.length);
        for (var index = 0; index < identities.length; index++) {
          writer
            ..writeString(identities[index])
            ..writeString(
              utf8.encode(
                '${_algorithm(identities[index])} · ${index == 0 ? 'local' : 'agent'}',
              ),
            );
        }
        socket.add(_frame(writer.takeBytes()));
      case 13:
        final publicKey = request.readString();
        final data = request.readString();
        final flags = request.readUint32();
        log.add((publicKey: publicKey, data: data, flags: flags));
        final algorithm = _algorithm(publicKey);
        final signature = _Writer()
          ..writeString(utf8.encode(algorithm))
          ..writeString(utf8.encode('signed:${data.length}'));
        socket.add(
          _frame(
            (_Writer()
                  ..writeByte(14)
                  ..writeString(signature.takeBytes()))
                .takeBytes(),
          ),
        );
      default:
        socket.add(_frame(const [5]));
    }
    await socket.flush();
  } on Object {
    // The client closes the socket as soon as it has its answer.
  } finally {
    socket.destroy();
  }
}

Future<Uint8List> _readFrame(Socket socket) async {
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
        if (buffer.length >= 4 + length) {
          return Uint8List.fromList(buffer.sublist(4, 4 + length));
        }
      }
      if (!await iterator.moveNext()) {
        throw StateError('agent client closed the connection');
      }
      buffer.addAll(iterator.current);
    }
  } finally {
    await iterator.cancel();
  }
}

Uint8List _frame(List<int> payload) =>
    (_Writer()
          ..writeUint32(payload.length)
          ..add(payload))
        .takeBytes();

Uint8List _publicKeyBlob(String algorithm, List<int> key) =>
    (_Writer()
          ..writeString(utf8.encode(algorithm))
          ..writeString(key))
        .takeBytes();

String _algorithm(Uint8List blob) => utf8.decode(_Reader(blob).readString());

String _signatureAlgorithm(Uint8List blob) =>
    utf8.decode(_Reader(blob).readString());

class _Writer {
  final _bytes = BytesBuilder();

  void add(List<int> value) => _bytes.add(value);

  void writeByte(int value) => _bytes.addByte(value);

  void writeUint32(int value) =>
      _bytes.add((ByteData(4)..setUint32(0, value)).buffer.asUint8List());

  void writeString(List<int> value) {
    writeUint32(value.length);
    _bytes.add(value);
  }

  Uint8List takeBytes() => _bytes.takeBytes();
}

class _Reader {
  _Reader(this._bytes);

  final Uint8List _bytes;
  var _offset = 0;

  int readByte() => _bytes[_offset++];

  int readUint32() {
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
    final value = Uint8List.fromList(_bytes.sublist(_offset, _offset + length));
    _offset += length;
    return value;
  }
}
