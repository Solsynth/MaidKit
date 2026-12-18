import 'package:hooks_riverpod/hooks_riverpod.dart';

/// What the workspace's home tab shows.
///
/// The home tab is one floor with two modes: the servers dashboard that makes
/// the workspace a place to observe and connect to hosts, and the coding-agents
/// control plane ([MaidAgentView]). Re-tapping the selected home tab introduces
/// the other mode in a confirmation sheet (`home_mode_sheet.dart`) before
/// switching; both keep their state once they have been visited.
enum HomeMode { dashboard, agents }

class HomeModeNotifier extends Notifier<HomeMode> {
  @override
  HomeMode build() => HomeMode.dashboard;

  void setMode(HomeMode mode) {
    if (state != mode) state = mode;
  }

  void toggle() {
    state = state == HomeMode.dashboard ? HomeMode.agents : HomeMode.dashboard;
  }
}

final homeModeProvider = NotifierProvider<HomeModeNotifier, HomeMode>(
  HomeModeNotifier.new,
);
