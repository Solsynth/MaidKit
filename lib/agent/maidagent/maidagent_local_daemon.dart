import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:toml/toml.dart';

import 'package:maid_kit/servers/maidcafe_service.dart';

const maidAgentDefaultLocalDaemonUrl = 'http://127.0.0.1:8747';

/// Connection settings for the MaidCafe daemon running on this device.
///
/// The daemon owns coding-agent processes (RPC, structured JSONL, ACP, PTY and
/// tmux) and persists their history. [url] is always loopback unless a user
/// explicitly configures an HTTPS reverse proxy; [secret] is the daemon API
/// bearer token (`daemon.agent.secret`, then `daemon.terminal.secret`, then
/// `daemon.metricsSecret`).
@immutable
class MaidAgentLocalDaemonConfig {
  const MaidAgentLocalDaemonConfig({
    this.url = maidAgentDefaultLocalDaemonUrl,
    this.secret,
    this.sourcePath,
  });

  final String url;
  final String? secret;

  /// Where this configuration was discovered from, when it was auto-detected
  /// from a local MaidCafe config file instead of saved in app settings.
  final String? sourcePath;

  bool get hasSecret => secret != null && secret!.trim().isNotEmpty;
  bool get isAutoDiscovered => sourcePath != null;

  MaidAgentLocalDaemonConfig copyWith({
    String? url,
    String? secret,
    bool clearSecret = false,
    String? sourcePath,
    bool clearSourcePath = false,
  }) => MaidAgentLocalDaemonConfig(
    url: url ?? this.url,
    secret: clearSecret ? null : (secret ?? this.secret),
    sourcePath: clearSourcePath ? null : (sourcePath ?? this.sourcePath),
  );

  @override
  bool operator ==(Object other) =>
      other is MaidAgentLocalDaemonConfig &&
      other.url == url &&
      other.secret == secret &&
      other.sourcePath == sourcePath;

  @override
  int get hashCode => Object.hash(url, secret, sourcePath);
}

/// Result of probing the local daemon for the Settings page.
@immutable
class MaidAgentLocalDaemonTestResult {
  const MaidAgentLocalDaemonTestResult({
    required this.connected,
    this.agentEnabled = false,
    this.version,
    this.error,
  });

  final bool connected;
  final bool agentEnabled;
  final String? version;
  final String? error;

  bool get ok => connected && agentEnabled;
}

/// Normalizes a local daemon endpoint (loopback HTTP or HTTPS) and strips
/// trailing slashes.
String normalizeMaidAgentLocalDaemonUrl(String value) =>
    normalizeMaidCafeLocalDaemonUrl(value);

/// Parses the relevant fields of a MaidCafe daemon TOML config.
///
/// Returns null when the file is not a daemon config. The URL is built from
/// `daemon.listen` (wildcard binds are reached on loopback) and the secret
/// follows the daemon's own precedence: `daemon.agent.secret`,
/// `daemon.terminal.secret`, then `daemon.metricsSecret`.
MaidAgentLocalDaemonConfig? parseMaidAgentLocalDaemonConfigToml(
  String text, {
  String? sourcePath,
}) {
  try {
    final root = TomlDocument.parse(text).toMap();
    final daemon = _asMap(root['daemon']);
    if (daemon == null) return null;
    final listen = daemon['listen']?.toString().trim() ?? '';
    final uri = _listenUri(listen);
    final agent = _asMap(daemon['agent']);
    final terminal = _asMap(daemon['terminal']);
    final secret = _cleanSecret(
      agent?['secret'] ??
          agent?['metricsSecret'] ??
          terminal?['secret'] ??
          daemon['metricsSecret'],
    );
    return MaidAgentLocalDaemonConfig(
      url: uri,
      secret: secret,
      sourcePath: sourcePath,
    );
  } catch (_) {
    return null;
  }
}

Map<String, dynamic>? _asMap(Object? value) {
  if (value is! Map) return null;
  return value.map((key, item) => MapEntry(key.toString(), item));
}

String? _cleanSecret(Object? raw) {
  final value = raw?.toString().trim();
  return value == null || value.isEmpty ? null : value;
}

String _listenUri(String listen) {
  var host = '127.0.0.1';
  var port = 8747;
  if (listen.isNotEmpty) {
    final lastColon = listen.lastIndexOf(':');
    if (lastColon > 0 && lastColon < listen.length - 1) {
      final parsed = int.tryParse(listen.substring(lastColon + 1));
      if (parsed != null && parsed > 0) port = parsed;
      final rawHost = listen
          .substring(0, lastColon)
          .replaceAll('[', '')
          .replaceAll(']', '')
          .trim();
      if (rawHost.isNotEmpty &&
          rawHost != '0.0.0.0' &&
          rawHost != '::' &&
          rawHost != '*') {
        host = rawHost;
      }
    } else {
      final parsed = int.tryParse(listen);
      if (parsed != null && parsed > 0) port = parsed;
    }
  }
  if (host.contains(':')) host = '[$host]';
  return 'http://$host:$port';
}

/// Persists local daemon settings and auto-discovers a MaidCafe config file
/// when the user has not saved one yet.
///
/// The secret is stored in the platform secure storage (with a preferences
/// fallback for environments where secure storage is unavailable). The URL is
/// non-secret metadata in shared preferences.
class MaidAgentLocalDaemonStore {
  MaidAgentLocalDaemonStore({
    SharedPreferencesAsync? preferences,
    FlutterSecureStorage? secureStorage,
    this.discoverLocalConfig = true,
    this.configCandidates,
  }) : _preferences = preferences ?? SharedPreferencesAsync(),
       _secureStorage = secureStorage ?? const FlutterSecureStorage();

  static const urlKey = 'maidagent_local_daemon_url_v1';
  static const secretKey = 'maidagent_local_daemon_secret_v1';

  final SharedPreferencesAsync _preferences;
  final FlutterSecureStorage _secureStorage;
  final bool discoverLocalConfig;

  /// Overrides the files searched when [discoverLocalConfig] is true.
  final List<String>? configCandidates;

  Future<MaidAgentLocalDaemonConfig> load() async {
    String? savedUrl;
    try {
      savedUrl = await _preferences.getString(urlKey);
    } catch (_) {
      savedUrl = null;
    }
    if (savedUrl != null && savedUrl.trim().isNotEmpty) {
      String url;
      try {
        url = normalizeMaidAgentLocalDaemonUrl(savedUrl);
      } catch (_) {
        url = maidAgentDefaultLocalDaemonUrl;
      }
      return MaidAgentLocalDaemonConfig(url: url, secret: await _readSecret());
    }
    if (discoverLocalConfig) {
      final discovered = await discover();
      if (discovered != null) return discovered;
    }
    return const MaidAgentLocalDaemonConfig();
  }

  /// Reads the first readable MaidCafe daemon config file that carries a
  /// listen address or agent credential.
  Future<MaidAgentLocalDaemonConfig?> discover() async {
    for (final path in configCandidates ?? defaultConfigCandidates()) {
      try {
        final file = File(path);
        if (!await file.exists()) continue;
        final text = await file.readAsString();
        final parsed = parseMaidAgentLocalDaemonConfigToml(
          text,
          sourcePath: path,
        );
        if (parsed != null && parsed.hasSecret) return parsed;
      } catch (_) {
        // Try the next candidate.
      }
    }
    return null;
  }

  Future<void> save(MaidAgentLocalDaemonConfig config) async {
    final normalized = normalizeMaidAgentLocalDaemonUrl(config.url);
    await _preferences.setString(urlKey, normalized);
    await _writeSecret(_cleanSecret(config.secret));
  }

  Future<String?> _readSecret() async {
    try {
      final value = await _secureStorage.read(key: secretKey);
      final cleaned = _cleanSecret(value);
      if (cleaned != null) return cleaned;
    } catch (_) {
      // Fall through to shared preferences.
    }
    try {
      return _cleanSecret(await _preferences.getString(secretKey));
    } catch (_) {
      return null;
    }
  }

  Future<void> _writeSecret(String? secret) async {
    try {
      if (secret == null) {
        await _secureStorage.delete(key: secretKey);
      } else {
        await _secureStorage.write(key: secretKey, value: secret);
      }
      try {
        await _preferences.remove(secretKey);
      } catch (_) {}
      return;
    } catch (_) {
      // Secure storage may be unavailable (tests, headless Linux); fall back.
    }
    try {
      if (secret == null) {
        await _preferences.remove(secretKey);
      } else {
        await _preferences.setString(secretKey, secret);
      }
    } catch (_) {}
  }

  static List<String> defaultConfigCandidates() {
    final paths = <String>[];
    final seen = <String>{};
    void add(String? raw) {
      final value = raw?.trim();
      if (value == null || value.isEmpty) return;
      if (seen.add(value)) paths.add(value);
    }

    final env = Platform.environment;
    add(env['MAIDCAFE_CONFIG']);
    final home = env['HOME'] ?? env['USERPROFILE'];
    if (home != null && home.isNotEmpty) {
      add('$home/.config/maidcafe/config.toml');
      add('$home/.config/maidcafe/config.local.toml');
      add('$home/.maidcafe/config.toml');
    }
    if (!kIsWeb) {
      add('/etc/maidcafe/config.toml');
      try {
        final cwd = Directory.current.path;
        // Development checkout layout: MaidKit next to MaidCafe.
        add('$cwd/../MaidCafe/config.local.toml');
        add('$cwd/../MaidCafe/config.toml');
        add('$cwd/MaidCafe/config.local.toml');
      } catch (_) {}
    }
    return paths;
  }
}
