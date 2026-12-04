import 'package:flutter/widgets.dart';

import 'terminal_session_adapter.dart';

/// Pauses periodic work while the workspace tab hosting this widget is
/// hidden behind another one.
///
/// A hidden tab stays mounted so terminals keep their scrollback (see
/// `_AnimatedPaneTabContent` in `tabs_screen.dart`), which also keeps every
/// `Timer.periodic` inside that tab alive. Widgets that poll remote state
/// mix in [TabVisibilityAware], check [tabVisible] before doing work, and
/// refresh once when the tab comes back, so a background tab neither holds
/// SSH/HTTP traffic nor wakes the CPU to answer nobody.
mixin TabVisibilityAware<T extends StatefulWidget> on State<T> {
  var _tabVisible = true;

  /// Whether the workspace tab holding this widget is the selected one.
  /// Always true where no workspace provides the signal (detail pages opened
  /// outside the tab shell, tests), so behavior is unchanged there.
  bool get tabVisible => _tabVisible;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final visible = TerminalViewportVisibility.of(context);
    if (visible == _tabVisible) return;
    _tabVisible = visible;
    onTabVisibilityChanged(visible);
  }

  /// The hosting tab became visible or hidden. Periodic work stops while
  /// hidden; override to also refresh at once when it returns, so the user
  /// never waits a whole interval to see fresh data.
  void onTabVisibilityChanged(bool visible) {}
}
