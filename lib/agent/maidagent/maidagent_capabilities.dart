import 'dart:convert';

import 'maidagent_models.dart';

/// Parses JSONL lines returned by `pi --mode rpc` / `omp --mode rpc` after
/// sending `{"type":"get_available_models"}` and `{"type":"get_state"}`.
MaidAgentCapabilities parsePiRpcCapabilities({
  required MaidAgentKind kind,
  required String hostKey,
  required String binaryPath,
  required String stdout,
  DateTime? now,
}) {
  final models = <MaidAgentModelOption>[];
  final seen = <String>{};
  String? defaultModel;
  String? defaultEffort;
  final globalEfforts = <String>{};

  for (final rawLine in const LineSplitter().convert(stdout)) {
    final line = rawLine.trim();
    if (!line.startsWith('{')) continue;
    final Object? decoded;
    try {
      decoded = jsonDecode(line);
    } catch (_) {
      continue;
    }
    if (decoded is! Map) continue;
    final map = decoded.map((k, v) => MapEntry(k.toString(), v));
    final type = map['type']?.toString();

    if (type == 'response') {
      final command = map['command']?.toString();
      final data = map['data'];
      if (command == 'get_available_models' && data is Map) {
        final rawModels = data['models'];
        if (rawModels is List) {
          for (final item in rawModels) {
            if (item is! Map) continue;
            final m = item.map((k, v) => MapEntry(k.toString(), v));
            final rawId = _str(m['id']);
            if (rawId == null) continue;
            final provider = _str(m['provider']);
            final canonicalId =
                (provider != null && !rawId.startsWith('$provider/'))
                ? '$provider/$rawId'
                : rawId;
            if (!seen.add(canonicalId)) continue;
            final displayName = _str(m['name']);
            final reasoning = m['reasoning'] == true;
            final efforts = <String>[];
            final thinking = m['thinking'];
            if (thinking is Map) {
              final rawEfforts = thinking['efforts'];
              if (rawEfforts is List) {
                for (final e in rawEfforts) {
                  final s = _str(e);
                  if (s != null && !efforts.contains(s)) {
                    efforts.add(s);
                    globalEfforts.add(s);
                  }
                }
              }
            }
            if (reasoning && efforts.isEmpty) {
              efforts.addAll(const [
                'off',
                'minimal',
                'low',
                'medium',
                'high',
                'xhigh',
              ]);
            }
            models.add(
              MaidAgentModelOption(
                id: canonicalId,
                displayName: displayName,
                provider: provider,
                supportsReasoning: reasoning || efforts.isNotEmpty,
                reasoningEfforts: efforts,
                contextWindow: _int(m['contextWindow']),
              ),
            );
          }
        }
      } else if (command == 'get_state' && data is Map) {
        final activeModel = data['model'];
        if (activeModel is Map) {
          final id = _str(activeModel['id']);
          final provider = _str(activeModel['provider']);
          if (id != null) {
            defaultModel = (provider != null && !id.startsWith('$provider/'))
                ? '$provider/$id'
                : id;
          }
        } else if (activeModel is String) {
          defaultModel = _str(activeModel);
        }
        defaultEffort =
            _str(data['thinkingLevel']) ??
            _str(data['reasoningEffort']) ??
            defaultEffort;
      }
    } else if (type == 'available_commands_update') {
      final commands = map['commands'];
      if (commands is List) {
        for (final cmd in commands) {
          if (cmd is! Map) continue;
          if (cmd['name']?.toString() != 'effort') continue;
          final subs = cmd['subcommands'];
          if (subs is List) {
            for (final sub in subs) {
              if (sub is Map) {
                final name = _str(sub['name']);
                if (name != null) globalEfforts.add(name);
              }
            }
          }
        }
      }
    }
  }

  return MaidAgentCapabilities(
    kind: kind,
    hostKey: hostKey,
    available: true,
    binaryPath: binaryPath,
    models: models,
    defaultModel: defaultModel ?? (models.isNotEmpty ? models.first.id : null),
    defaultReasoningEffort: defaultEffort,
    reasoningEfforts: _sortEfforts(globalEfforts),
    loadedAt: now ?? DateTime.now(),
  );
}

/// Parses `opencode models` stdout and optional `~/.config/opencode/opencode.json`.
MaidAgentCapabilities parseOpenCodeCapabilities({
  required String hostKey,
  required String binaryPath,
  required String modelsOutput,
  String? configJson,
  DateTime? now,
}) {
  String? defaultModel;
  final variantsByModel = <String, List<String>>{};
  final globalEfforts = <String>{};

  if (configJson != null && configJson.trim().isNotEmpty) {
    try {
      final decoded = jsonDecode(configJson);
      if (decoded is Map) {
        defaultModel = _str(decoded['model']);
        final providers = decoded['provider'];
        if (providers is Map) {
          for (final pEntry in providers.entries) {
            final pId = pEntry.key.toString();
            final pVal = pEntry.value;
            if (pVal is! Map) continue;
            final pModels = pVal['models'];
            if (pModels is! Map) continue;
            for (final mEntry in pModels.entries) {
              final mId = mEntry.key.toString();
              final fullId = mId.contains('/') ? mId : '$pId/$mId';
              final mVal = mEntry.value;
              if (mVal is! Map) continue;
              final variants = mVal['variants'];
              if (variants is Map) {
                final list = <String>[
                  for (final k in variants.keys)
                    if (k.toString().trim().isNotEmpty) k.toString().trim(),
                ];
                if (list.isNotEmpty) {
                  variantsByModel[fullId] = list;
                  globalEfforts.addAll(list);
                }
              }
            }
          }
        }
      }
    } catch (_) {
      // Ignore malformed config JSON; stdout models still work.
    }
  }

  final models = <MaidAgentModelOption>[];
  final seen = <String>{};
  for (final rawLine in const LineSplitter().convert(modelsOutput)) {
    final line = rawLine.trim();
    if (line.isEmpty ||
        line.startsWith('INFO') ||
        line.startsWith('WARN') ||
        line.startsWith('ERROR') ||
        line.contains(' ')) {
      continue;
    }
    if (!seen.add(line)) continue;
    final slash = line.indexOf('/');
    final provider = slash > 0 ? line.substring(0, slash) : null;
    final displayName = slash > 0 ? line.substring(slash + 1) : line;
    final variants = variantsByModel[line] ?? const <String>[];
    models.add(
      MaidAgentModelOption(
        id: line,
        displayName: displayName,
        provider: provider,
        supportsReasoning: variants.isNotEmpty,
        reasoningEfforts: variants,
      ),
    );
  }

  if (defaultModel != null && !seen.contains(defaultModel)) {
    final slash = defaultModel.indexOf('/');
    models.insert(
      0,
      MaidAgentModelOption(
        id: defaultModel,
        displayName: slash > 0
            ? defaultModel.substring(slash + 1)
            : defaultModel,
        provider: slash > 0 ? defaultModel.substring(0, slash) : null,
        supportsReasoning: variantsByModel[defaultModel]?.isNotEmpty ?? false,
        reasoningEfforts: variantsByModel[defaultModel] ?? const [],
      ),
    );
  }

  return MaidAgentCapabilities(
    kind: MaidAgentKind.opencode,
    hostKey: hostKey,
    available: true,
    binaryPath: binaryPath,
    models: models,
    defaultModel: defaultModel ?? (models.isNotEmpty ? models.first.id : null),
    reasoningEfforts: _sortEfforts(globalEfforts),
    loadedAt: now ?? DateTime.now(),
  );
}

/// Parses Codex CLI's `~/.codex/models_cache.json` and `~/.codex/config.toml`.
MaidAgentCapabilities parseCodexCapabilities({
  required String hostKey,
  required String binaryPath,
  String? modelsCacheJson,
  String? configToml,
  DateTime? now,
}) {
  String? defaultModel;
  String? defaultEffort;

  if (configToml != null && configToml.isNotEmpty) {
    final modelMatch = RegExp(
      r'''^\s*model\s*=\s*["']([^"']+)["']''',
      multiLine: true,
    ).firstMatch(configToml);
    defaultModel = _str(modelMatch?.group(1));
    final effortMatch = RegExp(
      r'''^\s*model_reasoning_effort\s*=\s*["']([^"']+)["']''',
      multiLine: true,
    ).firstMatch(configToml);
    defaultEffort = _str(effortMatch?.group(1));
  }

  final models = <MaidAgentModelOption>[];
  final seen = <String>{};
  final globalEfforts = <String>{};

  if (modelsCacheJson != null && modelsCacheJson.trim().isNotEmpty) {
    try {
      final decoded = jsonDecode(modelsCacheJson);
      final rawList = decoded is Map
          ? decoded['models']
          : (decoded is List ? decoded : null);
      if (rawList is List) {
        for (final item in rawList) {
          if (item is! Map) continue;
          final m = item.map((k, v) => MapEntry(k.toString(), v));
          final id = _str(m['slug']) ?? _str(m['id']) ?? _str(m['model']);
          if (id == null || !seen.add(id)) continue;
          final displayName = _str(m['display_name']) ?? _str(m['name']);
          final efforts = <String>[];
          final rawLevels =
              m['supported_reasoning_levels'] ?? m['reasoning_efforts'];
          if (rawLevels is List) {
            for (final lvl in rawLevels) {
              final effort = lvl is Map
                  ? _str(lvl['effort']) ?? _str(lvl['level'])
                  : _str(lvl);
              if (effort != null && !efforts.contains(effort)) {
                efforts.add(effort);
                globalEfforts.add(effort);
              }
            }
          }
          final modelDefaultEffort =
              _str(m['default_reasoning_level']) ??
              _str(m['default_reasoning_effort']);
          models.add(
            MaidAgentModelOption(
              id: id,
              displayName: displayName,
              provider: 'openai',
              supportsReasoning: efforts.isNotEmpty,
              reasoningEfforts: efforts,
              defaultReasoningEffort: modelDefaultEffort,
              contextWindow: _int(m['context_window']),
            ),
          );
        }
      }
    } catch (_) {
      // Fall back to config.toml default model if cache is malformed.
    }
  }

  if (defaultModel != null && !seen.contains(defaultModel)) {
    models.insert(
      0,
      MaidAgentModelOption(
        id: defaultModel,
        displayName: defaultModel,
        provider: 'openai',
        supportsReasoning: globalEfforts.isNotEmpty || defaultEffort != null,
        reasoningEfforts: _sortEfforts(globalEfforts),
        defaultReasoningEffort: defaultEffort,
      ),
    );
  }

  return MaidAgentCapabilities(
    kind: MaidAgentKind.codex,
    hostKey: hostKey,
    available: true,
    binaryPath: binaryPath,
    models: models,
    defaultModel: defaultModel ?? (models.isNotEmpty ? models.first.id : null),
    defaultReasoningEffort: defaultEffort,
    reasoningEfforts: _sortEfforts(globalEfforts),
    loadedAt: now ?? DateTime.now(),
  );
}

/// Parses Claude Code's `~/.claude/settings.json` and optional `claude --help`.
MaidAgentCapabilities parseClaudeCapabilities({
  required String hostKey,
  required String binaryPath,
  String? settingsJson,
  String? helpOutput,
  DateTime? now,
}) {
  String? defaultModel;
  String? defaultEffort;
  final models = <MaidAgentModelOption>[];
  final seen = <String>{};
  final efforts = <String>{};

  if (helpOutput != null && helpOutput.contains('--effort')) {
    // Parse choices from `--effort <level>` help text if listed, e.g. (low, medium, high, max).
    final match = RegExp(
      r'--effort[^\n]*?\(([^)]+)\)',
      caseSensitive: false,
    ).firstMatch(helpOutput);
    if (match != null) {
      for (final part in match.group(1)!.split(RegExp(r'[,|/]'))) {
        final cleaned = part.trim().toLowerCase().replaceAll(
          RegExp(r'[^a-z0-9_-]'),
          '',
        );
        if (cleaned.isNotEmpty && cleaned != 'or') efforts.add(cleaned);
      }
    }
    if (efforts.isEmpty) {
      efforts.addAll(const ['low', 'medium', 'high', 'max']);
    }
  }

  if (settingsJson != null && settingsJson.trim().isNotEmpty) {
    try {
      final decoded = jsonDecode(settingsJson);
      if (decoded is Map) {
        defaultModel = _str(decoded['model']);
        defaultEffort =
            _str(decoded['effortLevel']) ?? _str(decoded['reasoningEffort']);
        final rawAvailable = decoded['availableModels'];
        if (rawAvailable is List) {
          for (final item in rawAvailable) {
            final id = _str(item);
            if (id != null && seen.add(id)) {
              models.add(
                MaidAgentModelOption(
                  id: id,
                  displayName: id,
                  provider: 'anthropic',
                  supportsReasoning: efforts.isNotEmpty,
                  reasoningEfforts: _sortEfforts(efforts),
                ),
              );
            }
          }
        }
      }
    } catch (_) {
      // Ignore malformed settings.json.
    }
  }

  if (defaultModel != null && seen.add(defaultModel)) {
    models.insert(
      0,
      MaidAgentModelOption(
        id: defaultModel,
        displayName: defaultModel,
        provider: 'anthropic',
        supportsReasoning: efforts.isNotEmpty,
        reasoningEfforts: _sortEfforts(efforts),
        defaultReasoningEffort: defaultEffort,
      ),
    );
  }

  if (defaultEffort != null) efforts.add(defaultEffort);

  return MaidAgentCapabilities(
    kind: MaidAgentKind.claude,
    hostKey: hostKey,
    available: true,
    binaryPath: binaryPath,
    models: models,
    defaultModel: defaultModel,
    defaultReasoningEffort: defaultEffort,
    reasoningEfforts: _sortEfforts(efforts),
    loadedAt: now ?? DateTime.now(),
  );
}

const _effortOrder = [
  'off',
  'none',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'auto',
  'persistent',
];

List<String> _sortEfforts(Iterable<String> raw) {
  final list = raw.toSet().toList();
  list.sort((a, b) {
    final ia = _effortOrder.indexOf(a.toLowerCase());
    final ib = _effortOrder.indexOf(b.toLowerCase());
    if (ia >= 0 && ib >= 0) return ia.compareTo(ib);
    if (ia >= 0) return -1;
    if (ib >= 0) return 1;
    return a.compareTo(b);
  });
  return list;
}

String? _str(Object? v) {
  final s = v?.toString().trim();
  return s == null || s.isEmpty ? null : s;
}

int? _int(Object? v) =>
    v is num ? v.toInt() : int.tryParse(v?.toString() ?? '');
