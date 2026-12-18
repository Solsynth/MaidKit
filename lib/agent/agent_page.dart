import 'package:material_ui/material_ui.dart';

import 'agent_chat_view.dart';

/// The built-in assistant chat tab.
class AgentPage extends StatelessWidget {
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
  Widget build(BuildContext context) {
    return AgentChatView(
      tabId: tabId,
      autofocus: autofocus,
      onTitleChanged: onTitleChanged,
      onWorkingChanged: onWorkingChanged,
    );
  }
}
