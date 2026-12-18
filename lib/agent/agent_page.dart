import 'package:easy_localization/easy_localization.dart';
import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_symbols_icons/symbols.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/theme.dart';

import 'agent_chat_view.dart';
import 'maidagent/maidagent_providers.dart';
import 'maidagent/maidagent_view.dart';

enum _AgentPageMode { assistant, hostAgents }

/// The agent pane: the built-in assistant chat (unchanged) plus host coding
/// agents discovered over tmux/SSH and the MaidCafe `maidagent` module.
///
/// The assistant stays mounted while host agents are shown, so a draft or an
/// in-flight reply survives a look at a server's coding agent.
class AgentPage extends ConsumerStatefulWidget {
  const AgentPage({
    super.key,
    required this.tabId,
    required this.autofocus,
    required this.onTitleChanged,
    required this.onWorkingChanged,
  });

  final String tabId;
  final bool autofocus;
  final ValueChanged<String> onTitleChanged;
  final ValueChanged<bool> onWorkingChanged;

  @override
  ConsumerState<AgentPage> createState() => _AgentPageState();
}

class _AgentPageState extends ConsumerState<AgentPage> {
  var _mode = _AgentPageMode.assistant;

  @override
  Widget build(BuildContext context) {
    // Keeps the app-wide agent status watcher alive while any agent pane is
    // mounted; it notifies through the system-notification path when the
    // user has left the app and an agent starts waiting, goes idle, or dies.
    ref.watch(maidAgentStatusWatcherProvider);
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final chat = AgentChatView(
      tabId: widget.tabId,
      autofocus: widget.autofocus && _mode == _AgentPageMode.assistant,
      onTitleChanged: widget.onTitleChanged,
      onWorkingChanged: widget.onWorkingChanged,
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          color: scheme.surfaceContainerLow,
          padding: const EdgeInsets.fromLTRB(
            MaidKitSpace.sm,
            MaidKitSpace.xs,
            MaidKitSpace.sm,
            MaidKitSpace.xs,
          ),
          child: Row(
            children: [
              SegmentedButton<_AgentPageMode>(
                showSelectedIcon: false,
                style: ButtonStyle(
                  visualDensity: VisualDensity.compact,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  textStyle: WidgetStatePropertyAll(
                    theme.textTheme.labelMedium,
                  ),
                ),
                segments: [
                  ButtonSegment(
                    value: _AgentPageMode.assistant,
                    icon: const Icon(Symbols.smart_toy, size: 16),
                    label: Text('agentHostAssistant'.tr()),
                  ),
                  ButtonSegment(
                    value: _AgentPageMode.hostAgents,
                    icon: const Icon(Symbols.terminal, size: 16),
                    label: Text('agentHostAgents'.tr()),
                  ),
                ],
                selected: {_mode},
                onSelectionChanged: (selection) {
                  if (selection.isEmpty) return;
                  setState(() => _mode = selection.first);
                },
              ),
            ],
          ),
        ),
        Expanded(
          child: Stack(
            children: [
              Positioned.fill(
                child: Offstage(
                  offstage: _mode == _AgentPageMode.hostAgents,
                  child: chat,
                ),
              ),
              if (_mode == _AgentPageMode.hostAgents)
                const Positioned.fill(
                  child: Padding(
                    padding: EdgeInsets.all(MaidKitSpace.sm),
                    child: MaidAgentView(),
                  ),
                ),
            ],
          ),
        ),
      ],
    );
  }
}
