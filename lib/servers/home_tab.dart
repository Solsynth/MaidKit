import 'package:hooks_riverpod/hooks_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import 'package:maid_kit/agent/maidagent/maidagent_view.dart';

import 'home_mode.dart';
import 'servers_page.dart';
import 'terminal_session_adapter.dart';

/// The workspace floor: one home tab carrying both the servers dashboard and
/// MaidAgent, with the tab chip itself as the mode control (tapping the active
/// home tab introduces the other mode and confirms before switching).
///
/// Both modes stay mounted once visited, so flipping home mode never drops a
/// draft prompt, a session selection, a scroll position or the dashboard's
/// catalog state. The inactive mode is transparent, untouchable and excluded
/// from focus, and publishes `visible: false` so polling pauses while hidden.
/// MaidAgent mounts lazily on first visit so a dashboard-only session never
/// starts its scan timers.
class HomeTabView extends ConsumerStatefulWidget {
  const HomeTabView({super.key});

  @override
  ConsumerState<HomeTabView> createState() => _HomeTabViewState();
}

class _HomeTabViewState extends ConsumerState<HomeTabView> {
  var _agentsMounted = false;

  @override
  Widget build(BuildContext context) {
    final mode = ref.watch(homeModeProvider);
    if (mode == HomeMode.agents) _agentsMounted = true;

    return Stack(
      fit: StackFit.expand,
      children: [
        _HomeModeLayer(
          active: mode == HomeMode.dashboard,
          child: const ServerDashboardTab(),
        ),
        if (_agentsMounted)
          _HomeModeLayer(
            active: mode == HomeMode.agents,
            child: const MaidAgentView(),
          ),
      ],
    );
  }
}

/// One mode of the home tab: kept alive like a workspace tab, hidden by tone
/// and pointer exclusion rather than by being torn down.
class _HomeModeLayer extends StatelessWidget {
  const _HomeModeLayer({required this.active, required this.child});

  final bool active;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    // Combine the home tab's own mode with whichever workspace tab hosts it,
    // so a hidden home tab still pauses work in the mode that is selected.
    final workspaceVisible = TerminalViewportVisibility.of(context);
    return ExcludeFocus(
      excluding: !active,
      child: IgnorePointer(
        ignoring: !active,
        child: AnimatedOpacity(
          duration: const Duration(milliseconds: 160),
          curve: Curves.easeOut,
          opacity: active ? 1 : 0,
          child: AnimatedSlide(
            duration: const Duration(milliseconds: 160),
            curve: Curves.easeOut,
            offset: active ? Offset.zero : const Offset(0.015, 0),
            child: TickerMode(
              enabled: active,
              child: TerminalViewportVisibility(
                visible: active && workspaceVisible,
                child: child,
              ),
            ),
          ),
        ),
      ),
    );
  }
}
